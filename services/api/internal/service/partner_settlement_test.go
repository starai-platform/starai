package service

import (
	"sync"
	"testing"
	"time"
)

// settle sets the clock and settlement settings, restoring the settings afterwards.
func (e *partnerEnv) withSettings(day int, approval bool) {
	e.t.Helper()
	old, err := e.svc.Settings(e.ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { e.svc.UpdateSettings(e.ctx, old) })
	if _, err := e.svc.UpdateSettings(e.ctx, PartnerSettings{DefaultRateBP: old.DefaultRateBP, SettlementDay: day, StatementRequiresApproval: approval}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *partnerEnv) earnedAt(orderNo string, at time.Time) {
	e.t.Helper()
	if _, err := e.pool.Exec(e.ctx, `UPDATE partner_commissions SET earned_at=$1 WHERE order_no=$2`, at, orderNo); err != nil {
		e.t.Fatal(err)
	}
}

func (e *partnerEnv) run() int {
	e.t.Helper()
	n, err := e.svc.RunSettlement(e.ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	return n
}

type stmt struct {
	Status                                       string
	Commission, Clawback, Adjustment, Settlement int64
}

func (e *partnerEnv) statements(partner int64) map[string]stmt {
	e.t.Helper()
	rows, err := e.pool.Query(e.ctx, `
		SELECT to_char(period,'YYYY-MM'), status, ROUND(commission_total*100)::bigint, ROUND(clawback_total*100)::bigint,
		       ROUND(adjustment_total*100)::bigint, ROUND(settle_amount*100)::bigint
		FROM partner_statements WHERE partner_id=$1`, partner)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]stmt{}
	for rows.Next() {
		var p string
		var s stmt
		rows.Scan(&p, &s.Status, &s.Commission, &s.Clawback, &s.Adjustment, &s.Settlement)
		out[p] = s
	}
	return out
}

func (e *partnerEnv) balance(partner int64) int64 {
	e.t.Helper()
	var c int64
	e.pool.QueryRow(e.ctx, `SELECT COALESCE((SELECT ROUND(balance*100)::bigint FROM partner_balances WHERE partner_id=$1),0)`, partner).Scan(&c)
	return c
}

func futureDay(month time.Month, day, hour int) time.Time {
	return time.Date(time.Now().UTC().Year()+2, month, day, hour, 0, 0, 0, time.UTC)
}

func TestSettlementDayAndPeriod(t *testing.T) {
	e := newPartnerEnv(t)
	e.withSettings(5, false)
	a, _ := e.top(3000)
	b := e.sub(a, 1500)
	u := e.attributed(b)
	feb := e.mockRecharge(u, 100)
	e.earnedAt(feb, futureDay(time.February, 10, 12))
	late := e.mockRecharge(u, 100) // refunded before the settlement day
	e.earnedAt(late, futureDay(time.February, 28, 23))
	march := e.mockRecharge(u, 100)
	e.earnedAt(march, futureDay(time.March, 2, 8))
	if _, err := e.svc.RegisterRefund(e.ctx, late, 100, 0, ""); err != nil {
		t.Fatal(err)
	}

	e.clock = futureDay(time.March, 4, 23)
	e.run()
	if len(e.statements(a)) != 0 {
		t.Fatal("no statement before the settlement day")
	}
	e.clock = futureDay(time.March, 5, 0)
	e.run()
	period := futureDay(time.February, 1, 0).Format("2006-01")
	sa, sb := e.statements(a)[period], e.statements(b)[period]
	if sa.Status != "posted" || sa.Commission != 1500 || sa.Clawback != 0 || sb.Settlement != 1500 {
		t.Fatalf("statements a=%+v b=%+v", sa, sb)
	}
	if e.balance(a) != 1500 || e.balance(b) != 1500 {
		t.Fatalf("balances a=%d b=%d", e.balance(a), e.balance(b))
	}
	var status string
	e.pool.QueryRow(e.ctx, `SELECT status FROM partner_commissions WHERE order_no=$1 AND partner_id=$2`, march, a).Scan(&status)
	if status != "pending" {
		t.Fatalf("March commission %s, want pending", status)
	}
	if n := e.run(); len(e.statements(a)) != 1 || n != 0 && e.statements(a)[period] != sa {
		t.Fatalf("second run changed statements (created %d)", n)
	}
}

func TestSettlementConcurrentRunsCreateOne(t *testing.T) {
	e := newPartnerEnv(t)
	e.withSettings(1, false)
	a, _ := e.top(3000)
	u := e.attributed(a)
	o := e.mockRecharge(u, 50)
	e.earnedAt(o, futureDay(time.May, 3, 9))
	e.clock = futureDay(time.June, 1, 1)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := e.svc.RunSettlement(e.ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	var n int
	e.pool.QueryRow(e.ctx, `SELECT count(*) FROM partner_statements WHERE partner_id=$1`, a).Scan(&n)
	if n != 1 || e.balance(a) != 1500 {
		t.Fatalf("statements=%d balance=%d", n, e.balance(a))
	}
}

func TestSettlementApprovalAndNegativeCarry(t *testing.T) {
	e := newPartnerEnv(t)
	e.withSettings(1, true)
	a, _ := e.top(1000)
	u := e.attributed(a)
	o1 := e.mockRecharge(u, 50) // 5.00
	e.earnedAt(o1, futureDay(time.July, 3, 9))
	e.clock = futureDay(time.August, 1, 1)
	e.run()
	july := futureDay(time.July, 1, 0).Format("2006-01")
	if s := e.statements(a)[july]; s.Status != "pending_approval" || e.balance(a) != 0 {
		t.Fatalf("pending statement %+v balance %d", s, e.balance(a))
	}
	var pub string
	e.pool.QueryRow(e.ctx, `SELECT public_id FROM partner_statements WHERE partner_id=$1`, a).Scan(&pub)
	if err := e.svc.ApproveStatement(e.ctx, pub, 0); err != nil {
		t.Fatal(err)
	}
	wantUserError(t, e.svc.ApproveStatement(e.ctx, pub, 0))
	if e.balance(a) != 500 {
		t.Fatalf("balance after approval %d", e.balance(a))
	}

	// August: 2.00 earned, then the July order (settled) is refunded in full: −5.00, and a
	// −5.00 manual adjustment. 5.00 + 2.00 − 5.00 − 5.00 = −3.00.
	e.withSettings(1, false)
	o2 := e.mockRecharge(u, 20)
	e.earnedAt(o2, futureDay(time.August, 9, 9))
	if _, err := e.svc.RegisterRefund(e.ctx, o1, 50, 0, ""); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.AddAdjustment(e.ctx, a, -5, "测试扣减", 0); err != nil {
		t.Fatal(err)
	}
	e.clock = futureDay(time.September, 1, 1)
	e.run()
	aug := e.statements(a)[futureDay(time.August, 1, 0).Format("2006-01")]
	if aug.Commission != 200 || aug.Clawback != -500 || aug.Adjustment != -500 || aug.Settlement != -800 || e.balance(a) != -300 {
		t.Fatalf("august %+v balance %d", aug, e.balance(a))
	}
}

func TestSettlementViolationWithheld(t *testing.T) {
	e := newPartnerEnv(t)
	e.withSettings(1, false)
	a, _ := e.top(3000)
	if err := e.svc.AddAdjustment(e.ctx, a, 10, "补发", 0); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.StopPartner(e.ctx, a, PartnerStopViolation); err != nil {
		t.Fatal(err)
	}
	e.clock = futureDay(time.October, 2, 0)
	e.run()
	s := e.statements(a)[futureDay(time.September, 1, 0).Format("2006-01")]
	if s.Status != "withheld" || e.balance(a) != 0 {
		t.Fatalf("withheld %+v balance %d", s, e.balance(a))
	}
}

// TestSettlementConcurrentWithRefund reproduces BUG-01: a partial refund racing the
// monthly settlement must keep the partner's economic position at the post-refund net
// (18.00 on a 30.00 share after refunding 40 of 100), never the pre-refund 30.00 with no clawback.
func TestSettlementConcurrentWithRefund(t *testing.T) {
	const attempts = 8
	for i := 0; i < attempts; i++ {
		e := newPartnerEnv(t)
		e.withSettings(1, false)
		a, _ := e.top(3000)
		u := e.attributed(a)
		o := e.mockRecharge(u, 100) // pending commission 30.00
		e.earnedAt(o, futureDay(time.November, 10, 12))
		e.clock = futureDay(time.December, 15, 1)

		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := e.svc.RegisterRefund(e.ctx, o, 40, 0, "race"); err != nil {
				t.Errorf("attempt %d refund: %v", i, err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := e.svc.RunSettlement(e.ctx); err != nil {
				t.Errorf("attempt %d settle: %v", i, err)
			}
		}()
		wg.Wait()

		bal := e.balance(a)
		var pendingNet, clawbackOpen int64
		e.pool.QueryRow(e.ctx, `
			SELECT COALESCE(ROUND(SUM(amount - refunded_amount)*100),0)::bigint
			FROM partner_commissions WHERE partner_id=$1 AND order_no=$2 AND status='pending'`, a, o).Scan(&pendingNet)
		e.pool.QueryRow(e.ctx, `
			SELECT COALESCE(ROUND(SUM(amount)*100),0)::bigint FROM partner_adjustments
			WHERE partner_id=$1 AND order_no=$2 AND kind='clawback' AND statement_id IS NULL`, a, o).Scan(&clawbackOpen)
		economic := bal + clawbackOpen + pendingNet
		if economic != 1800 {
			t.Fatalf("attempt %d economic=%d (bal=%d clawbackOpen=%d pendingNet=%d), want 1800",
				i, economic, bal, clawbackOpen, pendingNet)
		}
	}
}

func TestPartnerSettingsValidation(t *testing.T) {
	e := newPartnerEnv(t)
	_, err := e.svc.UpdateSettings(e.ctx, PartnerSettings{DefaultRateBP: 3000, SettlementDay: 29})
	wantUserError(t, err)
	_, err = e.svc.UpdateSettings(e.ctx, PartnerSettings{DefaultRateBP: 10001, SettlementDay: 1})
	wantUserError(t, err)
}
