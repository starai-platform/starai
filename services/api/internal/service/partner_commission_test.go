package service

import (
	"fmt"
	"testing"
	"time"

	"github.com/starai/api/internal/billing"
)

func stopped(p partnerRow, stopType string) *partnerRow {
	p.Status = "stopped"
	p.StopType = &stopType
	return &p
}

func TestSplitCommission(t *testing.T) {
	a := partnerRow{ID: 1, Level: 1, RateBP: 3000, Status: "active"}
	b := partnerRow{ID: 2, Level: 2, ParentID: &a.ID, RateBP: 1500, Status: "active"}
	check := func(name string, got []commissionShare, want map[int64]int64) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s: got %+v want %v", name, got, want)
		}
		for _, s := range got {
			if want[s.PartnerID] != s.Cents {
				t.Fatalf("%s: got %+v want %v", name, got, want)
			}
		}
	}
	check("direct", splitCommission(10000, &a, nil), map[int64]int64{1: 3000})
	check("two levels", splitCommission(10000, &b, &a), map[int64]int64{1: 1500, 2: 1500})
	b125 := b
	b125.RateBP = 1250
	check("rounding", splitCommission(999, &b125, &a), map[int64]int64{1: 175, 2: 125})
	check("sub violation", splitCommission(10000, stopped(b, PartnerStopViolation), &a), map[int64]int64{1: 1500})
	check("sub normal stop", splitCommission(10000, stopped(b, PartnerStopNormal), &a), map[int64]int64{1: 1500, 2: 1500})
	check("top violation", splitCommission(10000, &b, stopped(a, PartnerStopViolation)), map[int64]int64{})
	check("top violation direct", splitCommission(10000, stopped(a, PartnerStopViolation), nil), map[int64]int64{})
	check("zero rate", splitCommission(10000, &partnerRow{ID: 9, Level: 1, RateBP: 0}, nil), map[int64]int64{})
}

// attributed creates a user attributed to the partner.
func (e *partnerEnv) attributed(partner int64) int64 {
	e.t.Helper()
	u, _ := e.user()
	code := e.code(partner)
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO partner_attributions (user_id, partner_id, code_id) VALUES ($1,$2,(SELECT id FROM partner_codes WHERE code=$3))`, u, partner, code); err != nil {
		e.t.Fatal(err)
	}
	return u
}

// commissions returns partner → amount in cents for an order (cancelled rows excluded).
func (e *partnerEnv) commissions(orderNo string) map[int64]int64 {
	e.t.Helper()
	rows, err := e.pool.Query(e.ctx, `SELECT partner_id, ROUND((amount-refunded_amount)*100)::bigint FROM partner_commissions WHERE order_no=$1 AND status<>'cancelled'`, orderNo)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	out := map[int64]int64{}
	for rows.Next() {
		var p, c int64
		rows.Scan(&p, &c)
		out[p] = c
	}
	return out
}

func (e *partnerEnv) pay() *PaymentService {
	return NewPaymentService(e.pool, billing.New(e.pool))
}

// mockRecharge pays a recharge through the mock channel and returns the order number.
func (e *partnerEnv) mockRecharge(user int64, amount float64) string {
	e.t.Helper()
	o, err := e.pay().CreateMockOrder(e.ctx, user, amount, "mock")
	if err != nil {
		e.t.Fatal(err)
	}
	return o.OrderNo
}

func TestCommissionOnMockRecharge(t *testing.T) {
	e := newPartnerEnv(t)
	a, _ := e.top(3000)
	b := e.sub(a, 1500)
	u := e.attributed(b)
	got := e.commissions(e.mockRecharge(u, 100))
	if got[a] != 1500 || got[b] != 1500 || len(got) != 2 {
		t.Fatalf("commissions %v", got)
	}
	// A user without attribution produces nothing.
	plain, _ := e.user()
	if got := e.commissions(e.mockRecharge(plain, 50)); len(got) != 0 {
		t.Fatalf("unattributed %v", got)
	}
}

func TestCommissionOnWebhookOnceAndCurrency(t *testing.T) {
	e := newPartnerEnv(t)
	a, _ := e.top(3000)
	u := e.attributed(a)
	pay := e.pay()
	orderNo := fmt.Sprintf("ord_ptw_%d_%d", time.Now().UnixNano(), partnerTestSeq.Add(1))
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO orders (order_no, user_id, channel, amount, currency, compute_credited, status) VALUES ($1,$2,'stripe',20,'USD',200,'pending')`, orderNo, u); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := pay.completeOrder(e.ctx, orderNo, "stripe", "pi_"+orderNo, 20, "usd", "d"); err != nil {
			t.Fatal(err)
		}
	}
	var rows int
	e.pool.QueryRow(e.ctx, `SELECT count(*) FROM partner_commissions WHERE order_no=$1`, orderNo).Scan(&rows)
	if got := e.commissions(orderNo); rows != 1 || got[a] != 600 {
		t.Fatalf("rows=%d commissions=%v", rows, got)
	}

	eur := fmt.Sprintf("ord_pte_%d_%d", time.Now().UnixNano(), partnerTestSeq.Add(1))
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO orders (order_no, user_id, channel, amount, currency, compute_credited, status) VALUES ($1,$2,'stripe',20,'EUR',200,'pending')`, eur, u); err != nil {
		t.Fatal(err)
	}
	if _, err := pay.completeOrder(e.ctx, eur, "stripe", "pi_"+eur, 20, "eur", "d"); err != nil {
		t.Fatal(err)
	}
	if got := e.commissions(eur); len(got) != 0 {
		t.Fatalf("non-USD commissions %v", got)
	}
}

func TestCommissionOnPlanPurchaseAndUpgrade(t *testing.T) {
	e := newPartnerEnv(t)
	a, _ := e.top(3000)
	u := e.attributed(a)
	pay := e.pay()
	plans := NewSubscriptionService(e.pool, billing.New(e.pool), pay, "https://starai.test")
	tag := fmt.Sprintf("pp%d", time.Now().UnixNano()%1e9)
	low, err := plans.UpsertPlan(e.ctx, PlanInput{Code: tag + "-b", Name: "B", TierRank: 1, MonthlyCredits: 100, MonthlyPrice: 10, IsEnabled: true})
	if err != nil {
		t.Fatal(err)
	}
	high, err := plans.UpsertPlan(e.ctx, PlanInput{Code: tag + "-p", Name: "P", TierRank: 2, MonthlyCredits: 300, MonthlyPrice: 30, IsEnabled: true})
	if err != nil {
		t.Fatal(err)
	}
	buy, err := plans.CreatePlanOrder(e.ctx, u, low.Code, PlanTermMonth, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := e.commissions(buy.OrderNo); got[a] != 300 {
		t.Fatalf("plan purchase %v", got)
	}
	up, err := plans.CreateUpgradeOrder(e.ctx, u, high.Code, true, "")
	if err != nil {
		t.Fatal(err)
	}
	want := mulRateCents(toCents(up.Amount), 3000)
	if got := e.commissions(up.OrderNo); want <= 0 || got[a] != want {
		t.Fatalf("upgrade amount %.2f commissions %v want %d", up.Amount, got, want)
	}
	var kind string
	e.pool.QueryRow(e.ctx, `SELECT order_type FROM partner_commissions WHERE order_no=$1`, up.OrderNo).Scan(&kind)
	if kind != OrderTypePlanUpgrade {
		t.Fatalf("order type %q", kind)
	}
}

func TestViolationStopCancelsPendingCommissions(t *testing.T) {
	e := newPartnerEnv(t)
	a, _ := e.top(3000)
	b := e.sub(a, 1000)
	u := e.attributed(b)
	first := e.mockRecharge(u, 100)
	if err := e.svc.StopPartner(e.ctx, b, PartnerStopViolation); err != nil {
		t.Fatal(err)
	}
	if got := e.commissions(first); got[b] != 0 || got[a] != 2000 {
		t.Fatalf("after violation stop %v", got)
	}
	later := e.mockRecharge(u, 100)
	if got := e.commissions(later); got[b] != 0 || got[a] != 2000 || len(got) != 1 {
		t.Fatalf("later order %v", got)
	}
}

func TestRefundBeforeAndAfterSettlement(t *testing.T) {
	e := newPartnerEnv(t)
	a, _ := e.top(3000)
	b := e.sub(a, 1500)
	u := e.attributed(b)

	// Before settlement: 40 of 100 refunded reduces both shares to 9.00.
	o1 := e.mockRecharge(u, 100)
	if _, err := e.svc.RegisterRefund(e.ctx, o1, 40, 0, "partial"); err != nil {
		t.Fatal(err)
	}
	if got := e.commissions(o1); got[a] != 900 || got[b] != 900 {
		t.Fatalf("after partial refund %v", got)
	}
	_, err := e.svc.RegisterRefund(e.ctx, o1, 60.01, 0, "")
	wantUserError(t, err) // more than the order
	if _, err := e.svc.RegisterRefund(e.ctx, o1, 60, 0, ""); err != nil {
		t.Fatal(err)
	}
	var cancelled int
	e.pool.QueryRow(e.ctx, `SELECT count(*) FROM partner_commissions WHERE order_no=$1 AND status='cancelled'`, o1).Scan(&cancelled)
	if cancelled != 2 {
		t.Fatalf("full refund should cancel both shares, cancelled=%d", cancelled)
	}

	// After settlement: a full refund creates −15.00 clawbacks for each partner.
	o2 := e.mockRecharge(u, 100)
	e.pool.Exec(e.ctx, `UPDATE partner_commissions SET status='settled' WHERE order_no=$1`, o2)
	res, err := e.svc.RegisterRefund(e.ctx, o2, 100, 0, "")
	if err != nil || res.ClawedBack != 2 {
		t.Fatalf("settled refund %+v %v", res, err)
	}
	clawback := func(p int64) int64 {
		var c int64
		e.pool.QueryRow(e.ctx, `SELECT COALESCE(ROUND(SUM(amount)*100),0)::bigint FROM partner_adjustments WHERE order_no=$1 AND partner_id=$2 AND kind='clawback'`, o2, p).Scan(&c)
		return c
	}
	if clawback(a) != -1500 || clawback(b) != -1500 {
		t.Fatalf("clawbacks a=%d b=%d", clawback(a), clawback(b))
	}
}

func TestRefundPartialsAddUpExactly(t *testing.T) {
	e := newPartnerEnv(t)
	a, _ := e.top(3333)
	u := e.attributed(a)
	o := e.mockRecharge(u, 9.99) // 3.33
	for _, part := range []float64{3.33, 3.33, 3.33} {
		if _, err := e.svc.RegisterRefund(e.ctx, o, part, 0, ""); err != nil {
			t.Fatal(err)
		}
	}
	var refunded, amount int64
	var status string
	e.pool.QueryRow(e.ctx, `SELECT ROUND(refunded_amount*100)::bigint, ROUND(amount*100)::bigint, status FROM partner_commissions WHERE order_no=$1`, o).Scan(&refunded, &amount, &status)
	if refunded != amount || status != "cancelled" {
		t.Fatalf("refunded=%d amount=%d status=%s", refunded, amount, status)
	}
}

func TestManualAdjustment(t *testing.T) {
	e := newPartnerEnv(t)
	a, _ := e.top(3000)
	wantUserError(t, e.svc.AddAdjustment(e.ctx, a, 10, " ", 0))
	wantUserError(t, e.svc.AddAdjustment(e.ctx, a, 0.001, "rounding to zero", 0))
	if err := e.svc.AddAdjustment(e.ctx, a, -12.5, "活动补差", 0); err != nil {
		t.Fatal(err)
	}
	var n int
	e.pool.QueryRow(e.ctx, `SELECT count(*) FROM partner_adjustments WHERE partner_id=$1 AND kind='manual' AND amount=-12.50 AND statement_id IS NULL`, a).Scan(&n)
	if n != 1 {
		t.Fatalf("manual adjustments=%d", n)
	}
}
