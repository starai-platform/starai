package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/starai/api/internal/billing"
)

// Plan tests run against a migrated database (SUBSCRIPTION_TEST_DATABASE_URL) with the
// real ledger and a controllable clock. Every test uses its own users and plan codes. The
// clocks start next year, so lot expiries are never in the database's past.

var planTestSeq atomic.Int64

type planEnv struct {
	t     *testing.T
	ctx   context.Context
	pool  *pgxpool.Pool
	b     *billing.Service
	pay   *PaymentService
	svc   *SubscriptionService
	clock time.Time
	tag   string
}

func newPlanEnv(t *testing.T, start time.Time) *planEnv {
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
	e := &planEnv{t: t, ctx: ctx, pool: pool, b: b, pay: NewPaymentService(pool, b), clock: start,
		tag: fmt.Sprintf("p%d%d", time.Now().UnixNano()%1e9, planTestSeq.Add(1))}
	e.svc = NewSubscriptionService(pool, b, e.pay, "https://starai.test")
	e.svc.now = func() time.Time { return e.clock }
	return e
}

// planFuture is month/day next year at 10:00 UTC.
func planFuture(month time.Month, day int) time.Time {
	return time.Date(time.Now().UTC().Year()+1, month, day, 10, 0, 0, 0, time.UTC)
}

func planPrice(v float64) *float64 { return &v }

func (e *planEnv) at(t time.Time) { e.clock = t }

func (e *planEnv) user() int64 {
	e.t.Helper()
	n := planTestSeq.Add(1)
	var id int64
	err := e.pool.QueryRow(e.ctx, `
		INSERT INTO users (public_id, referral_code, member_level_id)
		VALUES ($1, $2, (SELECT id FROM member_levels ORDER BY id LIMIT 1)) RETURNING id`,
		fmt.Sprintf("pu%d%d", time.Now().UnixNano()%1e12, n), fmt.Sprintf("%06d", (time.Now().UnixNano()/1000+n*7919)%900000+100000)).Scan(&id)
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *planEnv) plan(name string, tier int, credits, monthly float64, annual *float64) PlanDTO {
	e.t.Helper()
	p, err := e.svc.UpsertPlan(e.ctx, PlanInput{Code: e.tag + "-" + name, Name: name, TierRank: tier,
		MonthlyCredits: credits, MonthlyPrice: monthly, AnnualPrice: annual, IsEnabled: true})
	if err != nil {
		e.t.Fatal(err)
	}
	return p
}

// buy pays a plan through the mock channel.
func (e *planEnv) buy(user int64, p PlanDTO, term string) *OrderDTO {
	e.t.Helper()
	o, err := e.svc.CreatePlanOrder(e.ctx, user, p.Code, term, true, "")
	if err != nil {
		e.t.Fatalf("buy %s %s: %v", p.Name, term, err)
	}
	if o.Status != "paid" || o.OrderType != OrderTypePlan {
		e.t.Fatalf("mock purchase not paid: %+v", o)
	}
	return o
}

func (e *planEnv) upgrade(user int64, p PlanDTO) *OrderDTO {
	e.t.Helper()
	o, err := e.svc.CreateUpgradeOrder(e.ctx, user, p.Code, true, "")
	if err != nil {
		e.t.Fatalf("upgrade to %s: %v", p.Name, err)
	}
	return o
}

// pendingPlanOrder opens a Stripe checkout for a plan without paying it, like a payment
// page left open.
func (e *planEnv) pendingPlanOrder(cfg PaymentProviderConfig, user int64, p PlanDTO, term string) *OrderDTO {
	e.t.Helper()
	spec, err := e.svc.purchaseSpec(e.ctx, p.Code, term, "")
	if err != nil {
		e.t.Fatal(err)
	}
	o, err := e.pay.createPlanOrderWithConfig(e.ctx, cfg, user, spec, false)
	if err != nil || o.Status != "pending" {
		e.t.Fatalf("pending order: %+v, %v", o, err)
	}
	return o
}

// payOrder confirms a pending order the way the payment webhook does.
func (e *planEnv) payOrder(o *OrderDTO) {
	e.t.Helper()
	if _, err := e.pay.completeOrder(e.ctx, o.OrderNo, "stripe", "pi_"+o.OrderNo, o.Amount, "usd", "d"); err != nil {
		e.t.Fatalf("pay %s: %v", o.OrderNo, err)
	}
}

func (e *planEnv) view(user int64) *MyPlanDTO {
	e.t.Helper()
	v, err := e.svc.MyPlan(e.ctx, user)
	if err != nil {
		e.t.Fatal(err)
	}
	return v
}

func (e *planEnv) grantDue() {
	e.t.Helper()
	if _, err := e.svc.GrantDue(e.ctx); err != nil {
		e.t.Fatal(err)
	}
}

func (e *planEnv) remind() {
	e.t.Helper()
	if _, err := e.svc.SendExpiryReminders(e.ctx); err != nil {
		e.t.Fatal(err)
	}
}

type planLot struct {
	Remaining float64
	Expires   time.Time
}

// subLots returns the user's subscription lots in creation order.
func (e *planEnv) subLots(user int64) []planLot {
	e.t.Helper()
	rows, err := e.pool.Query(e.ctx, `SELECT remaining::float8, expires_at FROM credit_lots WHERE user_id=$1 AND source='subscription' ORDER BY id`, user)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var lots []planLot
	for rows.Next() {
		var l planLot
		if err := rows.Scan(&l.Remaining, &l.Expires); err != nil {
			e.t.Fatal(err)
		}
		lots = append(lots, l)
	}
	return lots
}

type planGrantRow struct {
	Month   int
	Kind    string
	Plan    string
	Credits float64
	Start   time.Time
	End     time.Time
	Granted bool
}

func (e *planEnv) grantRows(user int64) []planGrantRow {
	e.t.Helper()
	rows, err := e.pool.Query(e.ctx, `
		SELECT g.month_index, g.kind, sp.name, g.credits::float8, g.window_start, g.window_end, g.granted_at IS NOT NULL
		FROM subscription_grants g JOIN subscription_plans sp ON sp.id = g.plan_id
		WHERE g.user_id=$1 ORDER BY g.purchase_id, g.month_index, g.kind`, user)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	var out []planGrantRow
	for rows.Next() {
		var r planGrantRow
		if err := rows.Scan(&r.Month, &r.Kind, &r.Plan, &r.Credits, &r.Start, &r.End, &r.Granted); err != nil {
			e.t.Fatal(err)
		}
		out = append(out, r)
	}
	return out
}

func findQuote(quotes []UpgradeQuoteDTO, code string) UpgradeQuoteDTO {
	for _, q := range quotes {
		if q.PlanCode == code {
			return q
		}
	}
	return UpgradeQuoteDTO{}
}

// stripeStub answers Checkout Session requests and records the last form.
func (e *planEnv) stripeStub() (PaymentProviderConfig, func() url.Values) {
	var mu sync.Mutex
	var last url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mu.Lock()
		last = r.PostForm
		mu.Unlock()
		// Session ids are unique, like Stripe's (orders index provider_order_id).
		id := fmt.Sprintf("cs_plan_%d_%d", time.Now().UnixNano(), planTestSeq.Add(1))
		_, _ = fmt.Fprintf(w, `{"id":%q,"url":"https://checkout.stripe.test/%s"}`, id, id)
	}))
	e.t.Cleanup(server.Close)
	e.pay.httpClient, e.pay.stripeAPIBase = server.Client(), server.URL
	cfg := PaymentProviderConfig{Enabled: true, Provider: "stripe", Currency: "USD", ProductName: "StarAI Credits",
		SuccessURL: "https://starai.test/app/wallet?order={order_no}", CancelURL: "https://starai.test/app/wallet",
		StripeSecretKey: "sk_test_plan", StripeWebhookSecret: "whsec_plan", ExpireMinutes: 30, MinAmount: 1, MaxAmount: 5}
	return cfg, func() url.Values {
		mu.Lock()
		defer mu.Unlock()
		return last
	}
}

func TestPlanConfiguration(t *testing.T) {
	e := newPlanEnv(t, planFuture(time.March, 1))
	bad := []PlanInput{
		{Code: "bad code", Name: "X", MonthlyCredits: 1, MonthlyPrice: 1},
		{Code: e.tag + "-x", Name: "", MonthlyCredits: 1, MonthlyPrice: 1},
		{Code: e.tag + "-x", Name: "X", MonthlyCredits: 0, MonthlyPrice: 1},
		{Code: e.tag + "-x", Name: "X", MonthlyCredits: 1, MonthlyPrice: 0},
		{Code: e.tag + "-x", Name: "X", MonthlyCredits: 1, MonthlyPrice: 1, AnnualPrice: planPrice(0)},
		{Code: e.tag + "-x", Name: "X", MonthlyCredits: 1, MonthlyPrice: 9.999},
	}
	for i, in := range bad {
		if _, err := e.svc.UpsertPlan(e.ctx, in); err == nil {
			t.Fatalf("invalid plan %d accepted", i)
		}
	}
	basic := e.plan("Basic", 1, 1000, 10, nil)
	std := e.plan("Standard", 2, 3000, 20, planPrice(200))
	if basic.AnnualPrice != nil || basic.AnnualSavingPercent != 0 {
		t.Fatalf("monthly-only plan = %+v", basic)
	}
	if std.AnnualSavingPercent != 17 {
		t.Fatalf("annual saving = %d, want 17", std.AnnualSavingPercent)
	}
	user := e.user()
	// 不填年付价格就不提供年付
	if _, err := e.svc.CreatePlanOrder(e.ctx, user, basic.Code, PlanTermYear, true, ""); !errors.Is(err, ErrPlanTermUnavailable) {
		t.Fatalf("annual purchase of a monthly-only plan: %v", err)
	}
	if _, err := e.svc.CreatePlanOrder(e.ctx, user, basic.Code, "week", true, ""); !errors.Is(err, ErrPlanTermInvalid) {
		t.Fatalf("unknown term: %v", err)
	}
	// 下架的套餐不能购买
	pro := e.plan("Pro", 3, 5000, 35, planPrice(350))
	if _, err := e.svc.UpsertPlan(e.ctx, PlanInput{Code: pro.Code, Name: "Pro", TierRank: 3, MonthlyCredits: 5000,
		MonthlyPrice: 35, AnnualPrice: planPrice(350), IsEnabled: false}); err != nil {
		t.Fatal(err)
	}
	enabled, err := e.svc.ListPlans(e.ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range enabled {
		if p.Code == pro.Code {
			t.Fatal("disabled plan listed")
		}
	}
	all, err := e.svc.ListPlans(e.ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, p := range all {
		found = found || (p.Code == pro.Code && !p.IsEnabled)
	}
	if !found {
		t.Fatal("disabled plan missing from the admin list")
	}
	if _, err := e.svc.CreatePlanOrder(e.ctx, user, pro.Code, PlanTermMonth, true, ""); !errors.Is(err, ErrPlanNotFound) {
		t.Fatalf("purchase of a disabled plan: %v", err)
	}
	e.buy(user, std, PlanTermMonth)
	if _, err := e.svc.CreateUpgradeOrder(e.ctx, user, pro.Code, true, ""); !errors.Is(err, ErrPlanNotFound) {
		t.Fatalf("upgrade to a disabled plan: %v", err)
	}
}

func TestPlanPurchaseWhileActive(t *testing.T) {
	t0 := planFuture(time.December, 5)
	e := newPlanEnv(t, t0)
	cfg, _ := e.stripeStub()
	basic := e.plan("Basic", 1, 1000, 10, nil)
	std := e.plan("Standard", 2, 3000, 20, nil)
	user := e.user()
	end1 := addMonthsClamped(t0, 1)
	end2 := addMonthsClamped(end1, 1)
	// A payment page for Standard opened before the first purchase and paid later.
	late := e.pendingPlanOrder(cfg, user, std, PlanTermMonth)

	// 首次购买立即开始
	e.buy(user, basic, PlanTermMonth)
	v := e.view(user)
	if v.Current == nil || v.Current.Plan.Code != basic.Code || !v.Current.WindowStart.Equal(t0) || !v.Current.WindowEnd.Equal(end1) || v.Current.Credits != 1000 {
		t.Fatalf("current = %+v", v.Current)
	}
	if lots := e.subLots(user); len(lots) != 1 || lots[0].Remaining != 1000 || !lots[0].Expires.Equal(end1) {
		t.Fatalf("lots = %+v", lots)
	}

	// 有效期内不能再次购买，只能升级
	e.at(t0.Add(23 * 24 * time.Hour))
	if _, err := e.svc.CreatePlanOrder(e.ctx, user, std.Code, PlanTermMonth, true, ""); !errors.Is(err, ErrPlanActive) {
		t.Fatalf("purchase while a plan is active: %v", err)
	}
	if n := len(e.view(user).Purchases); n != 1 {
		t.Fatalf("purchases after the refused order = %d", n)
	}

	// 购买前打开的付款页在有效期内付款：顺延到当前套餐之后，开始前不发放算力
	e.payOrder(late)
	v = e.view(user)
	if v.Current.Plan.Code != basic.Code {
		t.Fatalf("current plan changed to %s", v.Current.Plan.Code)
	}
	if len(v.Queued) != 1 || v.Queued[0].PlanCode != std.Code || !v.Queued[0].StartsAt.Equal(end1) || !v.Queued[0].EndsAt.Equal(end2) {
		t.Fatalf("queued = %+v", v.Queued)
	}
	if v.MembershipEndsAt == nil || !v.MembershipEndsAt.Equal(end2) || !v.Preview.Extends || !v.Preview.StartsAt.Equal(end2) {
		t.Fatalf("membership end %v, preview %+v", v.MembershipEndsAt, v.Preview)
	}
	if len(v.Upcoming) != 1 || v.Upcoming[0].PlanName != "Standard" || !v.Upcoming[0].WindowStart.Equal(end1) {
		t.Fatalf("upcoming = %+v", v.Upcoming)
	}
	if lots := e.subLots(user); len(lots) != 1 {
		t.Fatalf("queued purchase granted at payment: %+v", lots)
	}
	e.at(end1.Add(-time.Minute))
	e.grantDue()
	if lots := e.subLots(user); len(lots) != 1 {
		t.Fatalf("queued purchase granted before it starts: %+v", lots)
	}

	// 顺延的购买开始时发放第 1 个月
	e.at(end1.Add(time.Minute))
	if v = e.view(user); v.Current == nil || v.Current.Plan.Code != std.Code || len(v.Queued) != 0 {
		t.Fatalf("after the first month: %+v", v.Current)
	}
	e.grantDue()
	lots := e.subLots(user)
	if len(lots) != 2 || lots[1].Remaining != 3000 || !lots[1].Expires.Equal(end2) {
		t.Fatalf("lots = %+v", lots)
	}
	if _, err := e.svc.CreatePlanOrder(e.ctx, user, basic.Code, PlanTermMonth, true, ""); !errors.Is(err, ErrPlanActive) {
		t.Fatalf("purchase while the queued plan runs: %v", err)
	}

	// 到期后可以重新购买，立即开始
	e.at(end2.Add(time.Hour))
	e.buy(user, basic, PlanTermMonth)
	if v = e.view(user); v.Current == nil || v.Current.Plan.Code != basic.Code || !v.Current.WindowStart.Equal(e.clock) || len(v.Queued) != 0 {
		t.Fatalf("purchase after the plans ended = %+v", v.Current)
	}
	if lots = e.subLots(user); len(lots) != 3 || lots[2].Remaining != 1000 {
		t.Fatalf("lots after buying again = %+v", lots)
	}
}

// 顺延的年付（购买前打开的付款页在有效期内付款）：开始前一个月都不发放，也不计入可用算力；
// 开始后按月发放。
func TestPlanQueuedAnnualWaitsForStart(t *testing.T) {
	t0 := planFuture(time.March, 3)
	e := newPlanEnv(t, t0)
	cfg, _ := e.stripeStub()
	pro := e.plan("Pro", 1, 3000, 10, nil)
	maxPlan := e.plan("Max", 2, 6000, 20, planPrice(200))
	user := e.user()
	annual := e.pendingPlanOrder(cfg, user, maxPlan, PlanTermYear)
	e.buy(user, pro, PlanTermMonth)
	e.at(t0.Add(time.Hour))
	e.payOrder(annual)
	end1 := addMonthsClamped(t0, 1)

	if lots := e.subLots(user); len(lots) != 1 || lots[0].Remaining != 3000 {
		t.Fatalf("lots before the annual purchase starts = %+v", lots)
	}
	summary, err := e.b.Summary(e.ctx, user)
	if err != nil || summary.BySource[billing.SourceSubscription] != 3000 {
		t.Fatalf("plan credits before the annual purchase starts = %v, %v", summary.BySource, err)
	}
	v := e.view(user)
	if len(v.Upcoming) != 12 || !v.Upcoming[0].WindowStart.Equal(end1) || v.Upcoming[0].Credits != 6000 {
		t.Fatalf("upcoming = %+v", v.Upcoming)
	}
	e.grantDue()
	if lots := e.subLots(user); len(lots) != 1 {
		t.Fatalf("annual purchase granted before it starts: %+v", lots)
	}

	e.at(end1.Add(time.Minute))
	e.grantDue()
	lots := e.subLots(user)
	if len(lots) != 2 || lots[1].Remaining != 6000 || !lots[1].Expires.Equal(addMonthsClamped(end1, 1)) {
		t.Fatalf("lots after the annual purchase starts = %+v", lots)
	}
	if rows := e.grantRows(user); len(rows) != 13 || !rows[1].Granted || rows[2].Granted {
		t.Fatalf("grant rows = %+v", rows)
	}
}

func TestPlanOrderThroughStripeCheckout(t *testing.T) {
	e := newPlanEnv(t, planFuture(time.April, 10))
	cfg, lastForm := e.stripeStub()
	std := e.plan("Standard", 2, 3000, 20, planPrice(200))
	user := e.user()
	spec, err := e.svc.purchaseSpec(e.ctx, std.Code, PlanTermYear, "https://origin.example")
	if err != nil {
		t.Fatal(err)
	}
	order, err := e.pay.createPlanOrderWithConfig(e.ctx, cfg, user, spec, false)
	if err != nil {
		t.Fatal(err)
	}
	// The amount comes from the plan and ignores the recharge limit (MaxAmount 5).
	if order.Status != "pending" || order.Amount != 200 || order.ComputeCredited != 36000 || order.CheckoutURL == "" {
		t.Fatalf("order = %+v", order)
	}
	form := lastForm()
	if form.Get("line_items[0][price_data][unit_amount]") != "20000" || form.Get("line_items[0][price_data][product_data][name]") != "Standard (12 months)" {
		t.Fatalf("checkout form = %v", form)
	}
	// BASE_URL wins over the request origin.
	if form.Get("success_url") != "https://starai.test/app/subscription?order_no="+order.OrderNo ||
		form.Get("cancel_url") != "https://starai.test/app/plans?canceled="+order.OrderNo {
		t.Fatalf("return urls = %s %s", form.Get("success_url"), form.Get("cancel_url"))
	}

	// 未付款不生效
	if v := e.view(user); v.Current != nil || len(v.Purchases) != 0 || len(v.Payments) != 0 || len(e.subLots(user)) != 0 {
		t.Fatal("unpaid order took effect")
	}
	if _, err := e.pay.completeOrder(e.ctx, order.OrderNo, "stripe", "pi_plan_"+e.tag, 150, "usd", "d1"); err == nil {
		t.Fatal("wrong amount accepted")
	}
	// 付款通知重复不会重复生效
	res, err := e.pay.completeOrder(e.ctx, order.OrderNo, "stripe", "pi_plan_"+e.tag, 200, "usd", "d1")
	if err != nil || res.AlreadyPaid || res.OrderType != OrderTypePlan || res.PlanName != "Standard" {
		t.Fatalf("completion = %+v, %v", res, err)
	}
	again, err := e.pay.completeOrder(e.ctx, order.OrderNo, "stripe", "pi_plan_"+e.tag, 200, "usd", "d1")
	if err != nil || !again.AlreadyPaid {
		t.Fatalf("replay = %+v, %v", again, err)
	}
	v := e.view(user)
	if v.Current == nil || v.Current.Purchase.Term != PlanTermYear || len(v.Purchases) != 1 || len(v.Upcoming) != 11 {
		t.Fatalf("view = %+v", v)
	}
	if p := v.Payments; len(p) != 1 || p[0].OrderNo != order.OrderNo || p[0].OrderType != OrderTypePlan || p[0].PlanName != "Standard" || p[0].Amount != 200 {
		t.Fatalf("payments = %+v", p)
	}
	if lots := e.subLots(user); len(lots) != 1 || lots[0].Remaining != 3000 {
		t.Fatalf("lots = %+v", lots)
	}
	// Plan orders are not recharges.
	var recharges int
	if err := e.pool.QueryRow(e.ctx, `SELECT COUNT(*) FROM wallet_transactions WHERE user_id=$1 AND type='online_recharge'`, user).Scan(&recharges); err != nil || recharges != 0 {
		t.Fatalf("recharge transactions = %d, %v", recharges, err)
	}
	if o, err := e.pay.GetUserOrder(e.ctx, user, order.OrderNo); err != nil || o.Status != "paid" || o.OrderType != OrderTypePlan || o.PlanName != "Standard" {
		t.Fatalf("user order = %+v, %v", o, err)
	}
}

func TestPlanAnnualMonthlyGrants(t *testing.T) {
	jan31 := planFuture(time.January, 31)
	e := newPlanEnv(t, jan31)
	std := e.plan("Standard", 2, 3000, 20, planPrice(200))
	user := e.user()
	e.buy(user, std, PlanTermYear)
	rows := e.grantRows(user)
	if len(rows) != 12 || !rows[0].Granted || rows[1].Granted {
		t.Fatalf("grant rows = %+v", rows)
	}
	// Months align to the 31st and use the last day of shorter months.
	feb, mar := addMonthsClamped(jan31, 1), addMonthsClamped(jan31, 2)
	if feb.Month() != time.February || feb.Day() < 28 || mar.Day() != 31 || !rows[1].Start.Equal(feb) || !rows[1].End.Equal(mar) {
		t.Fatalf("month 2 window %v - %v", rows[1].Start, rows[1].End)
	}

	e.at(feb.Add(-time.Minute))
	e.grantDue()
	if e.grantRows(user)[1].Granted {
		t.Fatal("month 2 granted early")
	}
	// 年付第 2 个月自动发放；同一个月只发放一次
	e.at(feb.Add(time.Minute))
	e.grantDue()
	e.grantDue()
	lots := e.subLots(user)
	if len(lots) != 2 || lots[1].Remaining != 3000 || !lots[1].Expires.Equal(mar) {
		t.Fatalf("lots after month 2 = %+v", lots)
	}

	// 年付期间修改每月算力：已购买的月份不变，新购买按新值
	e.plan("Standard", 2, 3500, 20, planPrice(200))
	e.at(mar.Add(time.Minute))
	e.grantDue()
	if lots = e.subLots(user); len(lots) != 3 || lots[2].Remaining != 3000 {
		t.Fatalf("month 3 after the change = %+v", lots)
	}
	other := e.user()
	e.buy(other, std, PlanTermMonth)
	if l := e.subLots(other); len(l) != 1 || l[0].Remaining != 3500 {
		t.Fatalf("new purchase after the change = %+v", l)
	}

	// After an outage, a month whose window already ended is still granted, usable for a day.
	e.at(addMonthsClamped(jan31, 4).Add(5 * 24 * time.Hour))
	e.grantDue()
	lots = e.subLots(user)
	if len(lots) != 5 || !lots[3].Expires.Equal(e.clock.Add(24*time.Hour)) || !lots[4].Expires.Equal(addMonthsClamped(jan31, 5)) {
		t.Fatalf("lots after the outage = %+v", lots)
	}
}

func TestPlanUpgradeMonthly(t *testing.T) {
	t0 := planFuture(time.December, 5)
	e := newPlanEnv(t, t0)
	cfg, _ := e.stripeStub()
	basic := e.plan("Basic", 1, 1000, 10, nil)
	std := e.plan("Standard", 2, 3000, 20, nil)
	pro := e.plan("Pro", 3, 5000, 35, nil)
	user := e.user()
	end1 := addMonthsClamped(t0, 1)

	// 没有生效中的套餐时不能升级
	if _, err := e.svc.CreateUpgradeOrder(e.ctx, user, std.Code, true, ""); !errors.Is(err, ErrNoCurrentPlan) {
		t.Fatalf("upgrade without a plan: %v", err)
	}
	next := e.pendingPlanOrder(cfg, user, basic, PlanTermMonth) // opened before the first purchase
	e.buy(user, basic, PlanTermMonth)
	e.at(t0.Add(10 * 24 * time.Hour))
	e.payOrder(next) // paid while the first is active: queued for the next month
	e.at(t0.Add(15 * 24 * time.Hour))
	// 不能升级到更低或相同档位
	if _, err := e.svc.CreateUpgradeOrder(e.ctx, user, basic.Code, true, ""); !errors.Is(err, ErrUpgradeNotHigher) {
		t.Fatalf("upgrade to the same plan: %v", err)
	}
	q := findQuote(e.view(user).Upgrades, std.Code)
	if !q.Available || q.Amount != 10 || q.CreditsNow != 2000 || q.RemainingMonths != 1 || !q.WindowEnd.Equal(end1) {
		t.Fatalf("quote = %+v", q)
	}
	// 月付 Basic 升级到 Standard
	order := e.upgrade(user, std)
	if order.Amount != 10 || order.OrderType != OrderTypePlanUpgrade || order.PlanName != "Standard" {
		t.Fatalf("upgrade order = %+v", order)
	}
	// The queued purchase has no lot yet: the top-up follows the current month's lot.
	lots := e.subLots(user)
	if len(lots) != 2 || lots[1].Remaining != 2000 || !lots[1].Expires.Equal(end1) {
		t.Fatalf("lots = %+v", lots)
	}
	v := e.view(user)
	if v.Current.Plan.Code != std.Code || v.Current.Credits != 3000 {
		t.Fatalf("current after upgrade = %+v", v.Current)
	}
	// 排队中的购买不受影响
	if len(v.Queued) != 1 || v.Queued[0].PlanCode != basic.Code {
		t.Fatalf("queued = %+v", v.Queued)
	}
	// A further upgrade pays and grants only the remaining difference.
	if q = findQuote(v.Upgrades, pro.Code); q.Amount != 15 || q.CreditsNow != 2000 {
		t.Fatalf("quote to Pro = %+v", q)
	}
	if _, err := e.svc.CreateUpgradeOrder(e.ctx, user, basic.Code, true, ""); !errors.Is(err, ErrUpgradeNotHigher) {
		t.Fatalf("downgrade through upgrade: %v", err)
	}
	e.at(end1.Add(time.Minute))
	e.grantDue()
	if v = e.view(user); v.Current.Plan.Code != basic.Code || v.Current.Credits != 1000 {
		t.Fatalf("queued purchase after start = %+v", v.Current)
	}
	if lots = e.subLots(user); len(lots) != 3 || lots[2].Remaining != 1000 || !lots[2].Expires.Equal(addMonthsClamped(end1, 1)) {
		t.Fatalf("queued purchase lot = %+v", lots)
	}
}

func TestPlanUpgradeAnnual(t *testing.T) {
	t0 := planFuture(time.February, 10)
	e := newPlanEnv(t, t0)
	basic := e.plan("Basic", 1, 1000, 10, planPrice(100))
	std := e.plan("Standard", 2, 3000, 20, planPrice(200))
	monthlyOnly := e.plan("Max", 3, 9000, 90, nil)
	user := e.user()
	e.buy(user, basic, PlanTermYear)
	e.at(addMonthsClamped(t0, 2).Add(time.Hour)) // month 3
	e.grantDue()
	// 目标套餐没有年付价格
	if _, err := e.svc.CreateUpgradeOrder(e.ctx, user, monthlyOnly.Code, true, ""); !errors.Is(err, ErrUpgradeNoAnnual) {
		t.Fatalf("upgrade to a monthly-only plan: %v", err)
	}
	q := findQuote(e.view(user).Upgrades, std.Code)
	if q.RemainingMonths != 10 || q.Amount != 83.33 || q.CreditsNow != 2000 {
		t.Fatalf("quote = %+v", q)
	}
	e.upgrade(user, std)
	// 购买记录逐笔列出实际付款：购买按当时的套餐和价格，升级只记补的差价
	if p := e.view(user).Payments; len(p) != 2 ||
		p[0].OrderType != OrderTypePlanUpgrade || p[0].PlanName != "Standard" || p[0].Amount != 83.33 ||
		p[1].OrderType != OrderTypePlan || p[1].PlanName != "Basic" || p[1].Term != PlanTermYear || p[1].Amount != 100 {
		t.Fatalf("payments = %+v", p)
	}
	// 年付升级后剩余月份按新套餐发放
	for _, r := range e.grantRows(user) {
		switch {
		case r.Kind == "upgrade":
			if r.Month != 3 || r.Credits != 2000 || !r.Granted || r.Plan != "Standard" {
				t.Fatalf("top-up = %+v", r)
			}
		case r.Month <= 3:
			if r.Plan != "Basic" || r.Credits != 1000 || !r.Granted {
				t.Fatalf("month %d = %+v", r.Month, r)
			}
		default:
			if r.Plan != "Standard" || r.Credits != 3000 || r.Granted {
				t.Fatalf("month %d = %+v", r.Month, r)
			}
		}
	}
	lots := e.subLots(user)
	if last := lots[len(lots)-1]; last.Remaining != 2000 || !last.Expires.Equal(addMonthsClamped(t0, 3)) {
		t.Fatalf("top-up lot = %+v", last)
	}
	e.at(addMonthsClamped(t0, 3).Add(time.Minute))
	e.grantDue()
	if lots = e.subLots(user); lots[len(lots)-1].Remaining != 3000 {
		t.Fatalf("month 4 = %+v", lots[len(lots)-1])
	}
}

func TestQuoteUpgradeRounding(t *testing.T) {
	cur := &CurrentPlanDTO{
		Purchase:   PlanPurchaseDTO{Term: PlanTermYear, Months: 12, Amount: 10000},
		Plan:       PlanDTO{TierRank: 1, MonthlyPrice: 1000, AnnualPrice: planPrice(10000), MonthlyCredits: 1000},
		MonthIndex: 3, Credits: 1000,
	}
	target := PlanDTO{Code: "std", TierRank: 2, IsEnabled: true, MonthlyPrice: 2000, AnnualPrice: planPrice(20000), MonthlyCredits: 3000}
	if q, err := quoteUpgrade(cur, target, "JPY"); err != nil || q.Amount != 8333 || q.RemainingMonths != 10 {
		t.Fatalf("JPY quote = %+v, %v", q, err)
	}
	if q, err := quoteUpgrade(cur, target, "USD"); err != nil || q.Amount != 8333.33 {
		t.Fatalf("USD quote = %+v, %v", q, err)
	}
	// Without a current annual price, the amount paid stands in for it.
	cur.Plan.AnnualPrice = nil
	cur.Purchase.Amount = 12000
	if q, err := quoteUpgrade(cur, target, "JPY"); err != nil || q.Amount != 6667 {
		t.Fatalf("quote from the amount paid = %+v, %v", q, err)
	}
	target.MonthlyCredits = 1000
	if _, err := quoteUpgrade(cur, target, "JPY"); !errors.Is(err, ErrUpgradeNoGain) {
		t.Fatalf("no credit gain: %v", err)
	}
}

func TestPlanUpgradeConfirmedLate(t *testing.T) {
	t0 := planFuture(time.May, 3)
	e := newPlanEnv(t, t0)
	cfg, _ := e.stripeStub()
	basic := e.plan("Basic", 1, 1000, 10, planPrice(100))
	std := e.plan("Standard", 2, 3000, 20, planPrice(200))

	// Annual: an upgrade ordered in month 3 is confirmed in month 4.
	user := e.user()
	e.buy(user, basic, PlanTermYear)
	e.at(addMonthsClamped(t0, 2).Add(time.Hour))
	e.grantDue()
	spec, err := e.svc.upgradeSpec(e.ctx, user, std.Code, "")
	if err != nil {
		t.Fatal(err)
	}
	order, err := e.pay.createPlanOrderWithConfig(e.ctx, cfg, user, spec, false)
	if err != nil {
		t.Fatal(err)
	}
	e.at(addMonthsClamped(t0, 3).Add(2 * time.Hour))
	e.grantDue()
	if _, err := e.pay.completeOrder(e.ctx, order.OrderNo, "stripe", "pi_late_"+e.tag, order.Amount, "usd", "d"); err != nil {
		t.Fatal(err)
	}
	month4End := addMonthsClamped(t0, 4)
	rows, err := e.pool.Query(e.ctx, `
		SELECT g.month_index, l.remaining::float8, l.expires_at FROM subscription_grants g JOIN credit_lots l ON l.id = g.lot_id
		WHERE g.user_id=$1 AND g.kind='upgrade' ORDER BY g.month_index`, user)
	if err != nil {
		t.Fatal(err)
	}
	var months []int
	for rows.Next() {
		var month int
		var remaining float64
		var expires time.Time
		if err := rows.Scan(&month, &remaining, &expires); err != nil {
			t.Fatal(err)
		}
		// The ended month 3 keeps its top-up until month 4 ends.
		if remaining != 2000 || !expires.Equal(month4End) {
			t.Fatalf("top-up for month %d: %v until %v", month, remaining, expires)
		}
		months = append(months, month)
	}
	rows.Close()
	if len(months) != 2 || months[0] != 3 || months[1] != 4 {
		t.Fatalf("top-up months = %v", months)
	}
	for _, r := range e.grantRows(user) {
		if r.Kind == "month" && r.Month >= 5 && (r.Credits != 3000 || r.Plan != "Standard") {
			t.Fatalf("month %d = %+v", r.Month, r)
		}
	}

	// Monthly: confirmed after the purchase ended, the top-up lasts a month.
	other := e.user()
	start := e.clock
	e.buy(other, basic, PlanTermMonth)
	e.at(start.Add(20 * 24 * time.Hour))
	spec, err = e.svc.upgradeSpec(e.ctx, other, std.Code, "")
	if err != nil {
		t.Fatal(err)
	}
	order, err = e.pay.createPlanOrderWithConfig(e.ctx, cfg, other, spec, false)
	if err != nil {
		t.Fatal(err)
	}
	e.at(addMonthsClamped(start, 1).Add(24 * time.Hour))
	if _, err := e.pay.completeOrder(e.ctx, order.OrderNo, "stripe", "pi_late2_"+e.tag, order.Amount, "usd", "d"); err != nil {
		t.Fatal(err)
	}
	lots := e.subLots(other)
	if len(lots) != 2 || lots[1].Remaining != 2000 || !lots[1].Expires.Equal(addMonthsClamped(e.clock, 1)) {
		t.Fatalf("late monthly top-up = %+v", lots)
	}
}

func TestPlanConcurrentPurchasesQueue(t *testing.T) {
	t0 := planFuture(time.June, 1)
	e := newPlanEnv(t, t0)
	cfg, _ := e.stripeStub()
	basic := e.plan("Basic", 1, 1000, 10, nil)
	user := e.user()
	// Two payment pages opened before either was paid, then paid at the same time.
	orders := []*OrderDTO{e.pendingPlanOrder(cfg, user, basic, PlanTermMonth), e.pendingPlanOrder(cfg, user, basic, PlanTermMonth)}
	var wg sync.WaitGroup
	errs := make(chan error, len(orders))
	for _, o := range orders {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := e.pay.completeOrder(e.ctx, o.OrderNo, "stripe", "pi_"+o.OrderNo, o.Amount, "usd", "d")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	v := e.view(user)
	if len(v.Purchases) != 2 {
		t.Fatalf("purchases = %+v", v.Purchases)
	}
	first, second := v.Purchases[1], v.Purchases[0]
	if !first.StartsAt.Equal(t0) || !second.StartsAt.Equal(first.EndsAt) {
		t.Fatalf("purchases overlap: %v-%v and %v-%v", first.StartsAt, first.EndsAt, second.StartsAt, second.EndsAt)
	}
	// Only the purchase that started is granted.
	if lots := e.subLots(user); len(lots) != 1 || lots[0].Remaining != 1000 {
		t.Fatalf("lots = %+v", lots)
	}
	// Buying again waits until both have ended.
	if _, err := e.svc.CreatePlanOrder(e.ctx, user, basic.Code, PlanTermMonth, true, ""); !errors.Is(err, ErrPlanActive) {
		t.Fatalf("purchase while plans are running: %v", err)
	}
}

func TestPlanExpiryReminder(t *testing.T) {
	t0 := planFuture(time.July, 1)
	e := newPlanEnv(t, t0)
	cfg, _ := e.stripeStub()
	basic := e.plan("Basic", 1, 1000, 10, nil)
	alone, renewed := e.user(), e.user()
	next := e.pendingPlanOrder(cfg, renewed, basic, PlanTermMonth)
	e.buy(alone, basic, PlanTermMonth)
	e.buy(renewed, basic, PlanTermMonth)
	e.payOrder(next) // queued after the first purchase
	end := addMonthsClamped(t0, 1)
	count := func(user int64) int {
		var n int
		if err := e.pool.QueryRow(e.ctx, `SELECT COUNT(*) FROM notifications WHERE user_id=$1 AND type=$2`, user, NotificationPlanExpiring).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	e.at(end.Add(-4 * 24 * time.Hour))
	e.remind()
	if count(alone) != 0 {
		t.Fatal("reminded more than 3 days ahead")
	}
	// 到期前 3 天提醒，只提醒一次；已有排队的购买则不提醒
	e.at(end.Add(-3*24*time.Hour + time.Minute))
	e.remind()
	e.remind()
	if count(alone) != 1 || count(renewed) != 0 {
		t.Fatalf("reminders: alone=%d renewed=%d", count(alone), count(renewed))
	}
	var content string
	if err := e.pool.QueryRow(e.ctx, `SELECT content FROM notifications WHERE user_id=$1 AND type=$2`, alone, NotificationPlanExpiring).Scan(&content); err != nil {
		t.Fatal(err)
	}
	var payload map[string]string
	if err := json.Unmarshal([]byte(content), &payload); err != nil || payload["plan"] != "Basic" {
		t.Fatalf("content = %s, %v", content, err)
	}
	if endsAt, err := time.Parse(time.RFC3339, payload["ends_at"]); err != nil || !endsAt.Equal(end) {
		t.Fatalf("ends_at = %s", payload["ends_at"])
	}
	// The renewed user is reminded before the queued purchase ends.
	e.at(addMonthsClamped(end, 1).Add(-2 * 24 * time.Hour))
	e.remind()
	if count(renewed) != 1 {
		t.Fatalf("renewed user reminders = %d", count(renewed))
	}
}

func TestPlanAdminListAndDetail(t *testing.T) {
	e := newPlanEnv(t, planFuture(time.August, 1))
	cfg, _ := e.stripeStub()
	basic := e.plan("Basic", 1, 1000, 10, planPrice(100))
	std := e.plan("Standard", 2, 3000, 20, planPrice(200))
	user := e.user()
	next := e.pendingPlanOrder(cfg, user, basic, PlanTermMonth)
	first := e.buy(user, basic, PlanTermYear)
	e.payOrder(next) // queued after the annual purchase
	e.upgrade(user, std)

	items, total, err := e.svc.ListPurchases(e.ctx, PurchaseActive, first.OrderNo, 1, 20)
	if err != nil || total != 1 || items[0].Status != PurchaseActive || items[0].PlanCode != std.Code || items[0].Months != 12 {
		t.Fatalf("active purchases = %+v (%d), %v", items, total, err)
	}
	// 实付金额是第一次付款加升级补的差价
	if items[0].Amount != 100 || items[0].PaidTotal != 200 {
		t.Fatalf("active purchase paid: first %v, total %v", items[0].Amount, items[0].PaidTotal)
	}
	queued, total, err := e.svc.ListPurchases(e.ctx, PurchaseQueued, items[0].UserPublicID, 1, 20)
	if err != nil || total != 1 || queued[0].Term != PlanTermMonth || queued[0].PaidTotal != 10 {
		t.Fatalf("queued purchases = %+v (%d), %v", queued, total, err)
	}
	if _, _, err := e.svc.ListPurchases(e.ctx, "bogus", "", 1, 20); err == nil {
		t.Fatal("unknown status accepted")
	}
	detail, err := e.svc.PurchaseDetail(e.ctx, items[0].PublicID)
	if err != nil {
		t.Fatal(err)
	}
	if detail.Purchase.PaidTotal != 200 {
		t.Fatalf("detail paid total = %v", detail.Purchase.PaidTotal)
	}
	granted := 0
	for _, g := range detail.Grants {
		if g.GrantedAt != nil {
			granted++
		}
	}
	if len(detail.Grants) != 13 || granted != 2 {
		t.Fatalf("grants = %d, granted = %d", len(detail.Grants), granted)
	}
	if len(detail.Orders) != 2 || detail.Orders[0].OrderType != OrderTypePlan || detail.Orders[1].OrderType != OrderTypePlanUpgrade {
		t.Fatalf("orders = %+v", detail.Orders)
	}
	if _, err := e.svc.PurchaseDetail(e.ctx, "plp_missing"); err == nil {
		t.Fatal("missing purchase found")
	}
}

// TestPlanLedgerConsistency runs last: plan grants keep wallet totals and lots in step.
func TestPlanLedgerConsistency(t *testing.T) {
	e := newPlanEnv(t, planFuture(time.September, 1))
	if n, err := e.b.CountLedgerMismatches(e.ctx); err != nil || n != 0 {
		t.Fatalf("ledger mismatches = %d, %v", n, err)
	}
}
