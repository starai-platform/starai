package service

import (
	"fmt"
	"testing"
	"time"
)

func TestPartnerStatsFigures(t *testing.T) {
	e := newPartnerEnv(t)
	a, aUser := e.top(3000)
	b := e.sub(a, 1500)
	uA := e.attributed(a)
	uB1 := e.attributed(b)
	e.attributed(b) // registers, never pays
	e.mockRecharge(uA, 100)
	oB := e.mockRecharge(uB1, 50)
	if _, err := e.svc.RegisterRefund(e.ctx, oB, 10, 0, ""); err != nil {
		t.Fatal(err)
	}
	r := StatsRange{From: time.Now().UTC().Add(-time.Hour), To: time.Now().UTC().Add(time.Hour)}
	stats, err := e.svc.Stats(e.ctx, aUser, "", r, "month")
	if err != nil {
		t.Fatal(err)
	}
	tot := stats.Totals
	if tot.Registrations != 3 || tot.PayingUsers != 2 || tot.PaidAmount != 140 || tot.Commission != 36 {
		t.Fatalf("totals %+v", tot)
	}
	if len(stats.Partners) != 2 {
		t.Fatalf("partners %+v", stats.Partners)
	}
	pa, pb := stats.Partners[0], stats.Partners[1]
	if pa.Registrations != 1 || pa.PaidAmount != 100 || pa.Commission != 30 || pa.MyCommission != nil {
		t.Fatalf("own row %+v", pa)
	}
	if pb.Registrations != 2 || pb.PayingUsers != 1 || pb.PaidAmount != 40 || pb.Commission != 6 || pb.MyCommission == nil || *pb.MyCommission != 6 {
		t.Fatalf("sub row %+v", pb)
	}
	if len(stats.Series) == 0 || stats.Series[len(stats.Series)-1].Commission != 36 {
		t.Fatalf("series %+v", stats.Series)
	}
	var codeRegs int
	for _, c := range stats.Codes {
		codeRegs += c.Registrations
	}
	if codeRegs != 1 {
		t.Fatalf("A's own codes should count 1 registration, got %d", codeRegs)
	}

	// The level-2 view has no breakdown and only its own commission.
	var bUser int64
	bUser, _ = e.user()
	e.pool.Exec(e.ctx, `UPDATE partners SET user_id=$1 WHERE id=$2`, bUser, b)
	sb, err := e.svc.Stats(e.ctx, bUser, "", r, "day")
	if err != nil {
		t.Fatal(err)
	}
	if sb.Partners != nil || sb.Totals.Commission != 6 || sb.Totals.Registrations != 2 {
		t.Fatalf("level-2 stats %+v", sb)
	}
	if _, err := e.svc.Stats(e.ctx, bUser, stats.Partners[0].Key, r, "day"); err != ErrPartnerForbidden {
		t.Fatalf("level-2 reading level-1 stats: %v", err)
	}
}

func TestMasking(t *testing.T) {
	if maskEmail("abcdef@gmail.com") != "ab***@gmail.com" || maskEmail("a@x.com") != "a***@x.com" {
		t.Fatal(maskEmail("abcdef@gmail.com"), maskEmail("a@x.com"))
	}
	if maskText("星光旅人") != "星***" || maskOrderNo("ord_123_abcdef") != "***abcdef" {
		t.Fatal("mask text/order")
	}
}

func TestPortalStatementsAll(t *testing.T) {
	e := newPartnerEnv(t)
	a, aUser := e.top(3000)
	b := e.sub(a, 1000)
	for i, p := range []int64{a, b} {
		if _, err := e.pool.Exec(e.ctx, `INSERT INTO partner_statements (public_id, partner_id, period, status) VALUES ($1,$2,'2003-03-01','posted')`,
			fmt.Sprintf("pst_all_%d_%d", time.Now().UnixNano(), i), p); err != nil {
			t.Fatal(err)
		}
	}
	items, total, err := e.svc.PortalStatements(e.ctx, aUser, "all", 1, 20)
	if err != nil || total != 2 || len(items) != 2 {
		t.Fatalf("all statements: %d %v", total, err)
	}
	own, total, err := e.svc.PortalStatements(e.ctx, aUser, "", 1, 20)
	if err != nil || total != 1 || own[0].PartnerLevel != 1 {
		t.Fatalf("own statements: %d %v", total, err)
	}
	// A level-2 partner asking for "all" gets only its own.
	bUser, _ := e.user()
	e.pool.Exec(e.ctx, `UPDATE partners SET user_id=$1 WHERE id=$2`, bUser, b)
	if _, total, err := e.svc.PortalStatements(e.ctx, bUser, "all", 1, 20); err != nil || total != 1 {
		t.Fatalf("level-2 all: %d %v", total, err)
	}
}
