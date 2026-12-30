package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Partner tests run against a migrated database (PARTNER_TEST_DATABASE_URL, falling back to
// SUBSCRIPTION_TEST_DATABASE_URL). Every test creates its own users and partners.
var partnerTestSeq atomic.Int64

type partnerEnv struct {
	t     *testing.T
	ctx   context.Context
	pool  *pgxpool.Pool
	svc   *PartnerService
	clock time.Time
}

func newPartnerEnv(t *testing.T) *partnerEnv {
	t.Helper()
	dsn := os.Getenv("PARTNER_TEST_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("SUBSCRIPTION_TEST_DATABASE_URL")
	}
	if dsn == "" {
		t.Skip("set PARTNER_TEST_DATABASE_URL to a migrated test database")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	e := &partnerEnv{t: t, ctx: ctx, pool: pool, svc: NewPartnerService(pool), clock: time.Now().UTC()}
	e.svc.now = func() time.Time { return e.clock }
	return e
}

func (e *partnerEnv) user() (int64, string) {
	e.t.Helper()
	n := partnerTestSeq.Add(1)
	pub := fmt.Sprintf("tu%d%d", time.Now().UnixNano()%1e12, n)
	var id int64
	err := e.pool.QueryRow(e.ctx, `
		INSERT INTO users (public_id, nickname, referral_code, member_level_id)
		VALUES ($1, $1, $2, (SELECT id FROM member_levels ORDER BY id LIMIT 1)) RETURNING id`,
		pub, fmt.Sprintf("%06d", (time.Now().UnixNano()/1000+n*7919)%900000+100000)).Scan(&id)
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO wallets (user_id) VALUES ($1) ON CONFLICT DO NOTHING`, id); err != nil {
		e.t.Fatal(err)
	}
	return id, pub
}

func (e *partnerEnv) id(publicID string) int64 {
	e.t.Helper()
	var id int64
	if err := e.pool.QueryRow(e.ctx, `SELECT id FROM partners WHERE public_id=$1`, publicID).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *partnerEnv) top(rateBP int) (int64, int64) {
	e.t.Helper()
	uid, pub := e.user()
	p, err := e.svc.CreateTopPartner(e.ctx, pub, "top-"+pub, rateBP)
	if err != nil {
		e.t.Fatal(err)
	}
	return e.id(p.PublicID), uid
}

func (e *partnerEnv) sub(parent int64, rateBP int) int64 {
	e.t.Helper()
	p, err := e.svc.CreateSubPartner(e.ctx, parent, fmt.Sprintf("sub%d", partnerTestSeq.Add(1)), rateBP)
	if err != nil {
		e.t.Fatal(err)
	}
	return e.id(p.PublicID)
}

func (e *partnerEnv) code(partner int64) string {
	e.t.Helper()
	c, err := e.svc.CreateCode(e.ctx, partner, "", "")
	if err != nil {
		e.t.Fatal(err)
	}
	return c.Code
}

func (e *partnerEnv) rate(partner int64) int {
	e.t.Helper()
	var bp int
	if err := e.pool.QueryRow(e.ctx, `SELECT rate_bp FROM partners WHERE id=$1`, partner).Scan(&bp); err != nil {
		e.t.Fatal(err)
	}
	return bp
}

func wantUserError(t *testing.T, err error) {
	t.Helper()
	var ue *PartnerUserError
	if !errors.As(err, &ue) {
		t.Fatalf("want a user-facing partner error, got %v", err)
	}
}

func TestPartnerOpenTop(t *testing.T) {
	e := newPartnerEnv(t)
	settings, err := e.svc.Settings(e.ctx)
	if err != nil || settings.DefaultRateBP != 3000 || settings.SettlementDay < 1 {
		t.Fatalf("settings %+v %v", settings, err)
	}
	_, pub := e.user()
	p, err := e.svc.CreateTopPartner(e.ctx, pub, "A", 3500)
	if err != nil || p.Level != 1 || p.RateBP != 3500 || !p.Bound {
		t.Fatalf("create: %+v %v", p, err)
	}
	_, err = e.svc.CreateTopPartner(e.ctx, pub, "A again", 3000)
	wantUserError(t, err)
}

func TestPartnerSubRules(t *testing.T) {
	e := newPartnerEnv(t)
	a, _ := e.top(3000)
	_, err := e.svc.CreateSubPartner(e.ctx, a, "too high", 3500)
	wantUserError(t, err)
	b := e.sub(a, 1500)
	_, err = e.svc.CreateSubPartner(e.ctx, b, "grandchild", 100)
	wantUserError(t, err)
	_, err = e.svc.UpdateRate(e.ctx, b, 3100, "partner", 0)
	wantUserError(t, err)
	if _, err := e.svc.UpdateRate(e.ctx, b, 1000, "partner", 0); err != nil || e.rate(b) != 1000 {
		t.Fatalf("lower sub rate: %v", err)
	}
}

func TestPartnerTopRateDropLowersSubs(t *testing.T) {
	e := newPartnerEnv(t)
	a, aUser := e.top(3000)
	b := e.sub(a, 2000)
	c := e.sub(a, 1000)
	if _, err := e.svc.UpdateRate(e.ctx, a, 1500, "admin", 0); err != nil {
		t.Fatal(err)
	}
	if e.rate(a) != 1500 || e.rate(b) != 1500 || e.rate(c) != 1000 {
		t.Fatalf("rates a=%d b=%d c=%d", e.rate(a), e.rate(b), e.rate(c))
	}
	var notes, changes int
	e.pool.QueryRow(e.ctx, `SELECT count(*) FROM notifications WHERE user_id=$1 AND title='二级代理比例已自动调整'`, aUser).Scan(&notes)
	e.pool.QueryRow(e.ctx, `SELECT count(*) FROM partner_rate_changes WHERE partner_id IN ($1,$2)`, a, b).Scan(&changes)
	if notes != 1 || changes != 2 {
		t.Fatalf("notifications=%d rate changes=%d", notes, changes)
	}
}

func TestPartnerStopCascade(t *testing.T) {
	e := newPartnerEnv(t)
	a, _ := e.top(3000)
	b := e.sub(a, 1000)
	e.code(a)
	e.code(b)
	if _, err := e.svc.CreateInvite(e.ctx, b); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.StopPartner(e.ctx, a, PartnerStopViolation); err != nil {
		t.Fatal(err)
	}
	var stopped, activeCodes, activeInvites int
	e.pool.QueryRow(e.ctx, `SELECT count(*) FROM partners WHERE id IN ($1,$2) AND status='stopped' AND stop_type='violation'`, a, b).Scan(&stopped)
	e.pool.QueryRow(e.ctx, `SELECT count(*) FROM partner_codes WHERE partner_id IN ($1,$2) AND status='active'`, a, b).Scan(&activeCodes)
	e.pool.QueryRow(e.ctx, `SELECT count(*) FROM partner_invites WHERE partner_id=$1 AND status='active'`, b).Scan(&activeInvites)
	if stopped != 2 || activeCodes != 0 || activeInvites != 0 {
		t.Fatalf("stopped=%d active codes=%d active invites=%d", stopped, activeCodes, activeInvites)
	}
	wantUserError(t, e.svc.StopPartner(e.ctx, a, PartnerStopNormal))
	_, err := e.svc.CreateCode(e.ctx, a, "", "")
	wantUserError(t, err)
}

// TestPartnerViolationCoversPreviouslyNormalStoppedSub reproduces BUG-02: a level-1
// violation stop must upgrade already normal-stopped level-2 partners and cancel their
// pending commissions so they cannot settle into balance.
func TestPartnerViolationCoversPreviouslyNormalStoppedSub(t *testing.T) {
	e := newPartnerEnv(t)
	e.withSettings(1, false)
	a, _ := e.top(3000)
	b := e.sub(a, 1500)
	u := e.attributed(b)
	o := e.mockRecharge(u, 100) // L2 share 15.00 pending
	e.earnedAt(o, futureDay(time.November, 5, 10))

	if err := e.svc.StopPartner(e.ctx, b, PartnerStopNormal); err != nil {
		t.Fatal(err)
	}
	var stopType string
	e.pool.QueryRow(e.ctx, `SELECT stop_type FROM partners WHERE id=$1`, b).Scan(&stopType)
	if stopType != PartnerStopNormal {
		t.Fatalf("precondition stop_type=%s", stopType)
	}

	if err := e.svc.StopPartner(e.ctx, a, PartnerStopViolation); err != nil {
		t.Fatal(err)
	}
	var bStatus, bStop string
	var pending int
	e.pool.QueryRow(e.ctx, `SELECT status, stop_type FROM partners WHERE id=$1`, b).Scan(&bStatus, &bStop)
	e.pool.QueryRow(e.ctx, `SELECT count(*) FROM partner_commissions WHERE partner_id=$1 AND status='pending'`, b).Scan(&pending)
	if bStatus != "stopped" || bStop != PartnerStopViolation || pending != 0 {
		t.Fatalf("after L1 violation: status=%s stop=%s pending=%d", bStatus, bStop, pending)
	}
	row, err := loadPartner(e.ctx, e.pool, b, false)
	if err != nil {
		t.Fatal(err)
	}
	dto, err := e.svc.balanceOf(e.ctx, row, 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if !dto.Frozen {
		t.Fatal("expected frozen after upgraded violation")
	}

	e.clock = futureDay(time.December, 15, 2)
	e.run()
	if e.balance(b) != 0 {
		t.Fatalf("previously normal-stopped L2 must not credit after L1 violation, balance=%d", e.balance(b))
	}
	if st, ok := e.statements(b)[futureDay(time.November, 1, 0).Format("2006-01")]; ok && st.Status == "posted" && st.Settlement > 0 {
		t.Fatalf("must not post positive settlement for upgraded violation sub: %+v", st)
	}
}

func TestNormalizePartnerCode(t *testing.T) {
	cases := map[string]bool{"zhang888": true, " LIVE01 ": true, "123456": false, "ABC": false, "ABCDEFGHIJKLMNOPQ": false, "AB-12": false}
	for in, want := range cases {
		if _, ok := NormalizePartnerCode(in); ok != want {
			t.Errorf("%q: got %v want %v", in, ok, want)
		}
	}
	if c, _ := NormalizePartnerCode("zhang888"); c != "ZHANG888" {
		t.Fatalf("normalized %q", c)
	}
	for i := 0; i < 50; i++ {
		c, err := randomPartnerCode()
		if _, ok := NormalizePartnerCode(c); err != nil || !ok {
			t.Fatalf("random code %q invalid", c)
		}
	}
	if formatRateBP(1250) != "12.5%" || formatRateBP(3000) != "30%" || formatRateBP(1205) != "12.05%" {
		t.Fatal("formatRateBP")
	}
}

func TestPartnerCodes(t *testing.T) {
	e := newPartnerEnv(t)
	a, _ := e.top(3000)
	_, err := e.svc.CreateCode(e.ctx, a, "123456", "")
	wantUserError(t, err)
	want := fmt.Sprintf("ZH%08d", (time.Now().UnixNano()/1000+partnerTestSeq.Add(1))%1e8)
	c, err := e.svc.CreateCode(e.ctx, a, "zh"+want[2:], "抖音直播间")
	if err != nil || c.Code != want || c.Label != "抖音直播间" {
		t.Fatalf("create code: %+v %v", c, err)
	}
	_, err = e.svc.CreateCode(e.ctx, a, want, "")
	wantUserError(t, err)
	other, _ := e.top(3000)
	wantUserError(t, e.svc.DisableCode(e.ctx, other, c.ID))
	if err := e.svc.DisableCode(e.ctx, a, c.ID); err != nil {
		t.Fatal(err)
	}
}

func TestPartnerInvites(t *testing.T) {
	e := newPartnerEnv(t)
	a, _ := e.top(3000)
	b := e.sub(a, 1000)
	old, err := e.svc.CreateInvite(e.ctx, b)
	if err != nil {
		t.Fatal(err)
	}
	token, _ := e.svc.CreateInvite(e.ctx, b)
	x, _ := e.user()
	_, err = e.svc.AcceptInvite(e.ctx, x, old)
	wantUserError(t, err) // replaced by the newer invite
	if info, err := e.svc.DescribeInvite(e.ctx, token); err != nil || info.RatePercent != 10 {
		t.Fatalf("describe: %+v %v", info, err)
	}
	p, err := e.svc.AcceptInvite(e.ctx, x, token)
	if err != nil || !p.Bound {
		t.Fatalf("accept: %+v %v", p, err)
	}
	y, _ := e.user()
	_, err = e.svc.AcceptInvite(e.ctx, y, token)
	wantUserError(t, err) // one-time

	// A stopped partner's account can never be bound again.
	c := e.sub(a, 1000)
	if err := e.svc.StopPartner(e.ctx, b, PartnerStopNormal); err != nil {
		t.Fatal(err)
	}
	t2, _ := e.svc.CreateInvite(e.ctx, c)
	_, err = e.svc.AcceptInvite(e.ctx, x, t2)
	wantUserError(t, err)

	// An account attributed to this level-2 partner cannot bind it.
	d := e.sub(a, 1000)
	code := e.code(d)
	z, _ := e.user()
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO partner_attributions (user_id, partner_id, code_id) VALUES ($1,$2,(SELECT id FROM partner_codes WHERE code=$3))`, z, d, code); err != nil {
		t.Fatal(err)
	}
	t3, _ := e.svc.CreateInvite(e.ctx, d)
	_, err = e.svc.AcceptInvite(e.ctx, z, t3)
	wantUserError(t, err)
}
