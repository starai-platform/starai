package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/starai/api/internal/billing"
)

// Subscription tests run against a migrated database with an in-memory Stripe fake and
// a controllable clock. Every test uses its own users and uniquely named plans.

var subTestSeq atomic.Int64

type subEnv struct {
	t     *testing.T
	ctx   context.Context
	pool  *pgxpool.Pool
	svc   *SubscriptionService
	fake  *fakeStripe
	clock time.Time
	tag   string
}

func newSubEnv(t *testing.T) *subEnv {
	t.Helper()
	dsn := os.Getenv("SUBSCRIPTION_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set SUBSCRIPTION_TEST_DATABASE_URL to a migrated test database")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	b := billing.New(pool)
	env := &subEnv{t: t, ctx: ctx, pool: pool, clock: time.Now().UTC().Truncate(time.Second), tag: fmt.Sprintf("t%d%d", time.Now().UnixNano()%1e9, subTestSeq.Add(1))}
	env.svc = NewSubscriptionService(pool, b, NewPaymentService(pool, b), "https://starai.test")
	env.svc.now = func() time.Time { return env.clock }
	env.fake = newFakeStripe(env.svc.now)
	env.svc.stripe = env.fake
	return env
}

func (e *subEnv) user() int64 {
	e.t.Helper()
	n := subTestSeq.Add(1)
	var id int64
	err := e.pool.QueryRow(e.ctx, `
		INSERT INTO users (public_id, referral_code, member_level_id)
		VALUES ($1, $2, (SELECT id FROM member_levels ORDER BY id LIMIT 1)) RETURNING id`,
		fmt.Sprintf("su%d%d", time.Now().UnixNano()%1e12, n), fmt.Sprintf("%06d", (time.Now().UnixNano()/1000+n*7919)%900000+100000)).Scan(&id)
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *subEnv) plan(name string, tier int, interval string, credits float64) PlanDTO {
	e.t.Helper()
	amount := int64(1000 * tier)
	p, err := e.svc.UpsertPlan(e.ctx, PlanInput{
		Code: e.tag + "-" + name, Name: name, TierRank: tier, Interval: interval, MonthlyCredits: credits, IsEnabled: true,
		StripePrices: map[string]string{
			"JPY": e.fake.addPrice("JPY", interval, amount, true),
			"USD": e.fake.addPrice("USD", interval, amount, true),
		},
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return p
}

func (e *subEnv) deliver(eventType, objectID string, extra map[string]any) error {
	obj := map[string]any{"id": objectID}
	for k, v := range extra {
		obj[k] = v
	}
	raw, _ := json.Marshal(map[string]any{"id": fmt.Sprintf("evt_%s_%d", e.tag, subTestSeq.Add(1)), "type": eventType, "data": map[string]any{"object": obj}})
	if !IsSubscriptionEvent(raw) {
		e.t.Fatalf("%s not routed to subscriptions", eventType)
	}
	return e.svc.HandleStripeEvent(e.ctx, raw)
}

func (e *subEnv) mustDeliver(eventType, objectID string, extra map[string]any) {
	e.t.Helper()
	if err := e.deliver(eventType, objectID, extra); err != nil {
		e.t.Fatalf("%s: %v", eventType, err)
	}
}

func (e *subEnv) sessionFor(publicID string) string {
	for id, s := range e.fake.sessions {
		if s.ClientReferenceID == publicID {
			return id
		}
	}
	e.t.Fatalf("no checkout session for %s", publicID)
	return ""
}

// subscribe runs a full checkout with paid first invoice and delivers its events.
func (e *subEnv) subscribe(user int64, plan PlanDTO, currency string) (publicID, stripeSubID string) {
	e.t.Helper()
	res, err := e.svc.StartCheckout(e.ctx, user, plan.Code, currency, "")
	if err != nil {
		e.t.Fatal(err)
	}
	session := e.sessionFor(res.PublicID)
	subID, invoiceID := e.fake.completeCheckout(session, true)
	e.mustDeliver("checkout.session.completed", session, map[string]any{"mode": "subscription"})
	e.mustDeliver("invoice.paid", invoiceID, nil)
	return res.PublicID, subID
}

type grantRow struct {
	Kind      string
	Credits   float64
	Plan      string
	Start     time.Time
	End       time.Time
	LotExpiry time.Time
}

func (e *subEnv) grants(publicID string) []grantRow {
	e.t.Helper()
	rows, err := e.pool.Query(e.ctx, `
		SELECT g.kind, g.credits::float8, p.code, g.window_start, g.window_end, l.expires_at
		FROM subscription_grants g JOIN subscriptions s ON s.id=g.subscription_id
		JOIN subscription_plans p ON p.id=g.plan_id JOIN credit_lots l ON l.id=g.lot_id
		WHERE s.public_id=$1 ORDER BY g.id`, publicID)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var out []grantRow
	for rows.Next() {
		var g grantRow
		if err := rows.Scan(&g.Kind, &g.Credits, &g.Plan, &g.Start, &g.End, &g.LotExpiry); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, g)
	}
	return out
}

func (e *subEnv) status(publicID string) (status string, planCode string, pending string) {
	e.t.Helper()
	if err := e.pool.QueryRow(e.ctx, `
		SELECT s.status, p.code, COALESCE(pp.code,'') FROM subscriptions s
		JOIN subscription_plans p ON p.id=s.plan_id LEFT JOIN subscription_plans pp ON pp.id=s.pending_plan_id
		WHERE s.public_id=$1`, publicID).Scan(&status, &planCode, &pending); err != nil {
		e.t.Fatal(err)
	}
	return
}

func (e *subEnv) balance(user int64) float64 {
	e.t.Helper()
	var b float64
	if err := e.pool.QueryRow(e.ctx, `SELECT compute_balance::float8 FROM wallets WHERE user_id=$1`, user).Scan(&b); err != nil {
		e.t.Fatal(err)
	}
	return b
}

func TestSubscriptionPlanPriceValidation(t *testing.T) {
	e := newSubEnv(t)
	oneTime := e.fake.addPrice("JPY", "", 980, false)
	_, err := e.svc.UpsertPlan(e.ctx, PlanInput{Code: e.tag + "-x", Name: "x", Interval: "month", MonthlyCredits: 10, StripePrices: map[string]string{"JPY": oneTime}})
	if err == nil || !strings.Contains(err.Error(), "不是循环计费价格") {
		t.Fatalf("one-time price accepted: %v", err)
	}
	usd := e.fake.addPrice("USD", "month", 999, true)
	if _, err = e.svc.UpsertPlan(e.ctx, PlanInput{Code: e.tag + "-x", Name: "x", Interval: "month", MonthlyCredits: 10, StripePrices: map[string]string{"JPY": usd}}); err == nil {
		t.Fatal("currency mismatch accepted")
	}
	yearly := e.fake.addPrice("JPY", "year", 9800, true)
	if _, err = e.svc.UpsertPlan(e.ctx, PlanInput{Code: e.tag + "-x", Name: "x", Interval: "month", MonthlyCredits: 10, StripePrices: map[string]string{"JPY": yearly}}); err == nil {
		t.Fatal("interval mismatch accepted")
	}
	monthly := e.fake.addPrice("JPY", "month", 980, true)
	plan, err := e.svc.UpsertPlan(e.ctx, PlanInput{Code: e.tag + "-x", Name: "x", Interval: "month", MonthlyCredits: 10, IsEnabled: true, StripePrices: map[string]string{"JPY": monthly}})
	if err != nil {
		t.Fatal(err)
	}
	if p, ok := plan.price("JPY"); !ok || p.UnitAmount != 980 {
		t.Fatalf("JPY price stored as %+v", plan.Prices)
	}
	// A disabled plan cannot be bought.
	if _, err = e.svc.UpsertPlan(e.ctx, PlanInput{Code: plan.Code, Name: "x", Interval: "month", MonthlyCredits: 10, IsEnabled: false, StripePrices: map[string]string{"JPY": monthly}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.StartCheckout(e.ctx, e.user(), plan.Code, "JPY", ""); !errors.Is(err, ErrPlanUnavailable) {
		t.Fatalf("disabled plan checkout = %v", err)
	}
}

func TestSubscriptionMonthlyLifecycle(t *testing.T) {
	e := newSubEnv(t)
	basic := e.plan("basic", 1, "month", 1000)
	user := e.user()

	// Checkout completed but payment not confirmed: no credits, not active.
	res, err := e.svc.StartCheckout(e.ctx, user, basic.Code, "JPY", "")
	if err != nil {
		t.Fatal(err)
	}
	session := e.sessionFor(res.PublicID)
	_, invoiceID := e.fake.completeCheckout(session, false)
	e.mustDeliver("checkout.session.completed", session, map[string]any{"mode": "subscription"})
	if st, _, _ := e.status(res.PublicID); st != SubIncomplete || len(e.grants(res.PublicID)) != 0 {
		t.Fatalf("unpaid checkout status=%s grants=%d", st, len(e.grants(res.PublicID)))
	}
	// Only one open subscription per user.
	if _, err := e.svc.StartCheckout(e.ctx, user, basic.Code, "JPY", ""); err == nil {
		t.Fatal("second checkout allowed while one is open")
	}

	// Payment confirmed: active, 1000 credits expiring at the period end.
	e.fake.payInvoice(invoiceID)
	e.mustDeliver("invoice.paid", invoiceID, nil)
	// The same invoice delivered again (new event id) grants nothing more.
	e.mustDeliver("invoice.paid", invoiceID, nil)
	g := e.grants(res.PublicID)
	if st, _, _ := e.status(res.PublicID); st != SubActive || len(g) != 1 || g[0].Credits != 1000 || !g[0].LotExpiry.Equal(g[0].End) {
		t.Fatalf("first period: status=%s grants=%+v", st, g)
	}
	if e.balance(user) != 1000 {
		t.Fatalf("balance = %v", e.balance(user))
	}

	// Renewal grants the next period; the first lot keeps its own expiry (no rollover).
	stripeSub := e.fake.sessions[session].SubscriptionID
	e.clock = g[0].End.Add(time.Minute)
	renewal := e.fake.renew(stripeSub, true)
	e.mustDeliver("invoice.paid", renewal, nil)
	g = e.grants(res.PublicID)
	if len(g) != 2 || !g[1].Start.Equal(g[0].End) || g[1].Credits != 1000 {
		t.Fatalf("renewal grants = %+v", g)
	}

	// Renewal fails: suspended, no new credits. A later successful retry restores it.
	e.clock = g[1].End.Add(time.Minute)
	failed := e.fake.renew(stripeSub, false)
	e.mustDeliver("invoice.payment_failed", failed, nil)
	if st, _, _ := e.status(res.PublicID); st != SubSuspended || len(e.grants(res.PublicID)) != 2 {
		t.Fatalf("after failed renewal status=%s", st)
	}
	e.fake.payInvoice(failed)
	e.mustDeliver("invoice.paid", failed, nil)
	if st, _, _ := e.status(res.PublicID); st != SubActive || len(e.grants(res.PublicID)) != 3 {
		t.Fatalf("after retry status=%s grants=%d", st, len(e.grants(res.PublicID)))
	}

	// Cancel keeps the period; resume undoes it; ending voids remaining credits.
	if _, err := e.svc.Cancel(e.ctx, user); err != nil {
		t.Fatal(err)
	}
	if st, _, _ := e.status(res.PublicID); st != SubCanceled {
		t.Fatalf("after cancel status=%s", st)
	}
	if _, err := e.svc.Resume(e.ctx, user); err != nil {
		t.Fatal(err)
	}
	if st, _, _ := e.status(res.PublicID); st != SubActive {
		t.Fatalf("after resume status=%s", st)
	}
	if _, err := e.svc.Cancel(e.ctx, user); err != nil {
		t.Fatal(err)
	}
	e.fake.endSubscription(stripeSub)
	e.mustDeliver("customer.subscription.deleted", stripeSub, nil)
	var active int
	if err := e.pool.QueryRow(e.ctx, `SELECT COUNT(*) FROM credit_lots WHERE user_id=$1 AND source='subscription' AND status='active'`, user).Scan(&active); err != nil {
		t.Fatal(err)
	}
	if st, _, _ := e.status(res.PublicID); st != SubExpired || active != 0 {
		t.Fatalf("after end status=%s active lots=%d", st, active)
	}
	// Currency is now locked to JPY.
	if _, err := e.svc.StartCheckout(e.ctx, user, basic.Code, "USD", ""); !errors.Is(err, ErrCurrencyLocked) {
		t.Fatalf("USD after JPY = %v", err)
	}
	if _, err := e.svc.StartCheckout(e.ctx, user, basic.Code, "JPY", ""); err != nil {
		t.Fatalf("resubscribe in JPY: %v", err)
	}
}

func TestSubscriptionUpgradeDowngradeAndRevert(t *testing.T) {
	e := newSubEnv(t)
	basic := e.plan("basic", 1, "month", 1000)
	standard := e.plan("standard", 2, "month", 3000)
	pro := e.plan("pro", 3, "month", 8000)
	yearly := e.plan("standard-year", 2, "year", 3000)
	user := e.user()
	publicID, stripeSub := e.subscribe(user, basic, "JPY")
	periodEnd := e.grants(publicID)[0].End

	// Upgrade mid-period: immediate switch, 2000 extra credits until the window ends.
	e.clock = e.clock.Add(15 * 24 * time.Hour)
	if _, err := e.svc.ChangePlan(e.ctx, user, standard.Code); err != nil {
		t.Fatal(err)
	}
	g := e.grants(publicID)
	if _, plan, _ := e.status(publicID); plan != standard.Code || len(g) != 2 || g[1].Kind != "upgrade" || g[1].Credits != 2000 || !g[1].End.Equal(periodEnd) {
		t.Fatalf("upgrade: plan=%s grants=%+v", plan, g)
	}
	// The upgrade webhook arriving later does not grant again.
	e.mustDeliver("invoice.paid", e.fake.subs[stripeSub].LatestInvoiceID, nil)
	if len(e.grants(publicID)) != 2 {
		t.Fatal("upgrade granted twice")
	}

	// A failed upgrade payment leaves the plan unchanged.
	e.fake.failUpgrade = true
	if _, err := e.svc.ChangePlan(e.ctx, user, pro.Code); !errors.Is(err, ErrUpgradePaymentFailed) {
		t.Fatalf("failed upgrade = %v", err)
	}
	e.fake.failUpgrade = false
	if _, plan, _ := e.status(publicID); plan != standard.Code {
		t.Fatalf("plan after failed upgrade = %s", plan)
	}

	// Downgrade is scheduled for the next period and can be reverted.
	if _, err := e.svc.ChangePlan(e.ctx, user, basic.Code); err != nil {
		t.Fatal(err)
	}
	if _, plan, pending := e.status(publicID); plan != standard.Code || pending != basic.Code {
		t.Fatalf("downgrade: plan=%s pending=%s", plan, pending)
	}
	if _, err := e.svc.RevertPendingChange(e.ctx, user); err != nil {
		t.Fatal(err)
	}
	if _, _, pending := e.status(publicID); pending != "" {
		t.Fatalf("revert left pending=%s", pending)
	}

	// Downgrade again and renew: the new period is billed and granted as Basic.
	if _, err := e.svc.ChangePlan(e.ctx, user, basic.Code); err != nil {
		t.Fatal(err)
	}
	e.clock = periodEnd.Add(time.Minute)
	renewal := e.fake.renew(stripeSub, true)
	e.mustDeliver("invoice.paid", renewal, nil)
	g = e.grants(publicID)
	if _, plan, pending := e.status(publicID); plan != basic.Code || pending != "" || g[len(g)-1].Credits != 1000 || g[len(g)-1].Plan != basic.Code {
		t.Fatalf("after downgrade renewal: plan=%s pending=%s last=%+v", plan, pending, g[len(g)-1])
	}

	// Switching to the yearly plan is deferred too and grants nothing now.
	before := len(e.grants(publicID))
	if _, err := e.svc.ChangePlan(e.ctx, user, yearly.Code); err != nil {
		t.Fatal(err)
	}
	if _, plan, pending := e.status(publicID); plan != basic.Code || pending != yearly.Code || len(e.grants(publicID)) != before {
		t.Fatalf("interval switch: plan=%s pending=%s", plan, pending)
	}
}

func TestSubscriptionYearlyMonthlyWindowsAndReconcile(t *testing.T) {
	e := newSubEnv(t)
	// Start on Jan 31 so the second window ends on the last day of February.
	e.clock = time.Date(time.Now().Year()+1, 1, 31, 10, 0, 0, 0, time.UTC)
	plan := e.plan("standard-year", 2, "year", 3000)
	user := e.user()
	publicID, stripeSub := e.subscribe(user, plan, "USD")
	g := e.grants(publicID)
	febEnd := time.Date(e.clock.Year(), 2, 28, 10, 0, 0, 0, time.UTC)
	if e.clock.Year()%4 == 0 {
		febEnd = febEnd.AddDate(0, 0, 1)
	}
	if len(g) != 1 || !g[0].End.Equal(febEnd) {
		t.Fatalf("first yearly window = %+v, want end %v", g, febEnd)
	}
	// Nothing new before the second window starts.
	if _, err := e.svc.ReconcileSubscriptions(e.ctx); err != nil {
		t.Fatal(err)
	}
	if len(e.grants(publicID)) != 1 {
		t.Fatal("second window granted early")
	}
	e.clock = febEnd.Add(time.Hour)
	for i := 0; i < 2; i++ {
		if _, err := e.svc.ReconcileSubscriptions(e.ctx); err != nil {
			t.Fatal(err)
		}
	}
	g = e.grants(publicID)
	if len(g) != 2 || !g[1].Start.Equal(febEnd) || g[1].Credits != 3000 {
		t.Fatalf("second window = %+v", g)
	}
	// An ended subscription receives no further windows.
	e.fake.endSubscription(stripeSub)
	e.mustDeliver("customer.subscription.deleted", stripeSub, nil)
	e.clock = e.clock.AddDate(0, 2, 0)
	if _, err := e.svc.ReconcileSubscriptions(e.ctx); err != nil {
		t.Fatal(err)
	}
	if len(e.grants(publicID)) != 2 {
		t.Fatal("ended subscription kept receiving credits")
	}
}

func TestSubscriptionMissedWebhookAndAdminResync(t *testing.T) {
	e := newSubEnv(t)
	plan := e.plan("basic", 1, "month", 1000)
	user := e.user()
	publicID, stripeSub := e.subscribe(user, plan, "JPY")
	end := e.grants(publicID)[0].End
	// Renewal paid at Stripe, but the webhook never arrives.
	e.clock = end.Add(2 * time.Hour)
	e.fake.renew(stripeSub, true)
	if _, err := e.svc.ReconcileSubscriptions(e.ctx); err != nil {
		t.Fatal(err)
	}
	if len(e.grants(publicID)) != 2 {
		t.Fatalf("reconcile did not repair missed renewal: %+v", e.grants(publicID))
	}
	// Manual resync is idempotent.
	for i := 0; i < 2; i++ {
		if _, err := e.svc.AdminResync(e.ctx, publicID); err != nil {
			t.Fatal(err)
		}
	}
	if len(e.grants(publicID)) != 2 {
		t.Fatal("resync granted twice")
	}
}

func TestSubscriptionWebhookEdgeCases(t *testing.T) {
	e := newSubEnv(t)
	plan := e.plan("basic", 1, "month", 1000)

	// The invoice can arrive before the checkout event; metadata links it.
	user := e.user()
	res, err := e.svc.StartCheckout(e.ctx, user, plan.Code, "JPY", "")
	if err != nil {
		t.Fatal(err)
	}
	session := e.sessionFor(res.PublicID)
	stripeSub, invoiceID := e.fake.completeCheckout(session, true)
	e.mustDeliver("invoice.paid", invoiceID, nil)
	e.mustDeliver("checkout.session.completed", session, map[string]any{"mode": "subscription"})
	if st, _, _ := e.status(res.PublicID); st != SubActive || len(e.grants(res.PublicID)) != 1 {
		t.Fatalf("out-of-order events: status=%s grants=%d", st, len(e.grants(res.PublicID)))
	}

	// A dispute only flags the subscription.
	before := e.balance(user)
	charge := e.fake.addDispute(invoiceID)
	e.mustDeliver("charge.dispute.created", "dp_"+e.tag, map[string]any{"charge": charge, "reason": "fraudulent"})
	var flagged bool
	if err := e.pool.QueryRow(e.ctx, `SELECT dispute_flag FROM subscriptions WHERE public_id=$1`, res.PublicID).Scan(&flagged); err != nil || !flagged {
		t.Fatalf("dispute not flagged: %v %v", flagged, err)
	}
	if st, _, _ := e.status(res.PublicID); st != SubActive || e.balance(user) != before {
		t.Fatal("dispute changed subscription or credits")
	}
	_ = stripeSub

	// An abandoned checkout expires and no longer blocks a new one.
	user2 := e.user()
	res2, err := e.svc.StartCheckout(e.ctx, user2, plan.Code, "USD", "")
	if err != nil {
		t.Fatal(err)
	}
	e.mustDeliver("checkout.session.expired", e.sessionFor(res2.PublicID), map[string]any{"mode": "subscription"})
	if st, _, _ := e.status(res2.PublicID); st != SubExpired {
		t.Fatalf("expired checkout status=%s", st)
	}
	if _, err := e.svc.StartCheckout(e.ctx, user2, plan.Code, "USD", ""); err != nil {
		t.Fatalf("new checkout after expiry: %v", err)
	}

	// A processed event delivered twice has no second effect; one-time payment events are
	// not routed to subscriptions.
	raw, _ := json.Marshal(map[string]any{"id": "evt_dup_" + e.tag, "type": "invoice.paid", "data": map[string]any{"object": map[string]any{"id": invoiceID}}})
	for i := 0; i < 2; i++ {
		if err := e.svc.HandleStripeEvent(e.ctx, raw); err != nil {
			t.Fatal(err)
		}
	}
	if len(e.grants(res.PublicID)) != 1 {
		t.Fatal("duplicate event granted twice")
	}
	payment, _ := json.Marshal(map[string]any{"id": "evt_pay", "type": "checkout.session.completed", "data": map[string]any{"object": map[string]any{"id": "cs_x", "mode": "payment"}}})
	if IsSubscriptionEvent(payment) {
		t.Fatal("one-time payment event routed to subscriptions")
	}
}

func TestSubscriptionConcurrentCheckoutCreatesOne(t *testing.T) {
	e := newSubEnv(t)
	plan := e.plan("basic", 1, "month", 1000)
	user := e.user()
	var wg sync.WaitGroup
	var ok atomic.Int32
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := e.svc.StartCheckout(e.ctx, user, plan.Code, "JPY", ""); err == nil {
				ok.Add(1)
			}
		}()
	}
	wg.Wait()
	var open int
	if err := e.pool.QueryRow(e.ctx, `SELECT COUNT(*) FROM subscriptions WHERE user_id=$1 AND status='incomplete'`, user).Scan(&open); err != nil {
		t.Fatal(err)
	}
	if ok.Load() != 1 || open != 1 {
		t.Fatalf("concurrent checkouts ok=%d open=%d", ok.Load(), open)
	}
}

func TestAddMonthsClamped(t *testing.T) {
	jan31 := time.Date(2027, 1, 31, 8, 0, 0, 0, time.UTC)
	for k, want := range map[int]string{1: "2027-02-28", 2: "2027-03-31", 3: "2027-04-30", 13: "2028-02-29"} {
		if got := addMonthsClamped(jan31, k).Format("2006-01-02"); got != want {
			t.Fatalf("Jan 31 + %d months = %s, want %s", k, got, want)
		}
	}
	from, to := monthlyWindow(jan31, addMonthsClamped(jan31, 12), 12)
	if from.Format("2006-01-02") != "2027-12-31" || to.Format("2006-01-02") != "2028-01-31" {
		t.Fatalf("12th window = %v - %v", from, to)
	}
	if math.Abs(float64(addMonthsClamped(jan31, 0).Sub(jan31))) > 0 {
		t.Fatal("zero months moved the date")
	}
}

func TestSubscriptionWebhookFailureIsRecordedAndRetried(t *testing.T) {
	e := newSubEnv(t)
	plan := e.plan("basic", 1, "month", 1000)
	user := e.user()
	res, err := e.svc.StartCheckout(e.ctx, user, plan.Code, "JPY", "")
	if err != nil {
		t.Fatal(err)
	}
	_, invoiceID := e.fake.completeCheckout(e.sessionFor(res.PublicID), true)
	eventID := "evt_retry_" + e.tag
	raw, _ := json.Marshal(map[string]any{"id": eventID, "type": "invoice.paid", "data": map[string]any{"object": map[string]any{"id": invoiceID}}})

	// Stripe is unavailable: the event is recorded as failed and an error is returned, so
	// the webhook answers with a non-2xx status and Stripe delivers it again.
	e.fake.failNextInvoiceRead = true
	if err := e.svc.HandleStripeEvent(e.ctx, raw); err == nil {
		t.Fatal("processing failure was not reported")
	}
	var result, message string
	if err := e.pool.QueryRow(e.ctx, `SELECT result, error FROM stripe_events WHERE event_id=$1`, eventID).Scan(&result, &message); err != nil {
		t.Fatal(err)
	}
	if result != "failed" || message == "" || len(e.grants(res.PublicID)) != 0 {
		t.Fatalf("after failure: result=%s error=%q grants=%d", result, message, len(e.grants(res.PublicID)))
	}

	// The redelivery succeeds and grants once.
	if err := e.svc.HandleStripeEvent(e.ctx, raw); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(e.ctx, `SELECT result, error FROM stripe_events WHERE event_id=$1`, eventID).Scan(&result, &message); err != nil {
		t.Fatal(err)
	}
	if result != "processed" || message != "" || len(e.grants(res.PublicID)) != 1 {
		t.Fatalf("after retry: result=%s error=%q grants=%d", result, message, len(e.grants(res.PublicID)))
	}
}

func TestSubscriptionPlanRepricingKeepsExistingSubscribers(t *testing.T) {
	e := newSubEnv(t)
	basic := e.plan("basic", 1, "month", 1000)
	oldJPY, _ := basic.price("JPY")
	oldUSD, _ := basic.price("USD")
	user := e.user()
	publicID, stripeSub := e.subscribe(user, basic, "JPY")
	end := e.grants(publicID)[0].End

	// The plan is repriced: new purchases use the new Stripe price.
	newJPY := e.fake.addPrice("JPY", "month", 1500, true)
	updated, err := e.svc.UpsertPlan(e.ctx, PlanInput{Code: basic.Code, Name: basic.Name, TierRank: 1, Interval: "month", MonthlyCredits: 1000, IsEnabled: true,
		StripePrices: map[string]string{"JPY": newJPY, "USD": oldUSD.StripePriceID}})
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := updated.price("JPY"); p.StripePriceID != newJPY || p.UnitAmount != 1500 || len(updated.Prices) != 2 {
		t.Fatalf("repriced plan prices = %+v", updated.Prices)
	}

	// The existing subscriber still renews on the old price, is still credited, and sees
	// the amount they will actually be charged.
	e.clock = end.Add(time.Minute)
	renewal := e.fake.renew(stripeSub, true)
	e.mustDeliver("invoice.paid", renewal, nil)
	if len(e.grants(publicID)) != 2 {
		t.Fatalf("renewal on the old price was not credited: %+v", e.grants(publicID))
	}
	me, err := e.svc.MySubscription(e.ctx, user)
	if err != nil || me.NextChargeAmount == nil || *me.NextChargeAmount != oldJPY.UnitAmount {
		t.Fatalf("next charge = %v, %v; want %v", me.NextChargeAmount, err, oldJPY.UnitAmount)
	}

	// A new subscriber is checked out on the new price.
	res, err := e.svc.StartCheckout(e.ctx, e.user(), basic.Code, "JPY", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := e.fake.sessions[e.sessionFor(res.PublicID)].priceID; got != newJPY {
		t.Fatalf("new checkout price = %s, want %s", got, newJPY)
	}
}
