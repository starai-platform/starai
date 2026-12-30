package service

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/starai/api/internal/billing"
	"github.com/starai/api/internal/cache"
)

func (e *partnerEnv) auth() *AuthService {
	return NewAuthService(e.pool, billing.New(e.pool), "test-secret")
}

func (e *partnerEnv) email() string {
	return fmt.Sprintf("pt%d%d@example.com", time.Now().UnixNano()%1e12, partnerTestSeq.Add(1))
}

func (e *partnerEnv) userIDByPublic(pub string) int64 {
	e.t.Helper()
	var id int64
	if err := e.pool.QueryRow(e.ctx, `SELECT id FROM users WHERE public_id=$1`, pub).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	return id
}

// attribution returns the partner the user is attributed to (0 if none) and whether the
// user has an ordinary referrer.
func (e *partnerEnv) attribution(userID int64) (int64, bool) {
	e.t.Helper()
	var partner int64
	var hasReferrer bool
	if err := e.pool.QueryRow(e.ctx, `
		SELECT COALESCE((SELECT partner_id FROM partner_attributions WHERE user_id=u.id),0), u.referrer_id IS NOT NULL
		FROM users u WHERE u.id=$1`, userID).Scan(&partner, &hasReferrer); err != nil {
		e.t.Fatal(err)
	}
	return partner, hasReferrer
}

func TestSignupCodeKinds(t *testing.T) {
	e := newPartnerEnv(t)
	a := e.auth()
	if sc, err := a.ResolveSignupCode(e.ctx, ""); err != nil || sc.PartnerID != 0 || sc.ReferrerID != nil {
		t.Fatalf("empty: %+v %v", sc, err)
	}
	for _, bad := range []string{"ABC", "AB-1234", "999999X!", "000000"} {
		if _, err := a.ResolveSignupCode(e.ctx, bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	p, _ := e.top(3000)
	code := e.code(p)
	sc, err := a.ResolveSignupCode(e.ctx, " "+string([]rune(code)[0:1])+toLower(code[1:])+" ")
	if err != nil || sc.PartnerID != p || sc.ReferrerID != nil {
		t.Fatalf("partner code: %+v %v", sc, err)
	}
}

func toLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

func TestSignupAttributionAllPaths(t *testing.T) {
	e := newPartnerEnv(t)
	a := e.auth()
	top, _ := e.top(3000)
	sub := e.sub(top, 1500)
	code := e.code(sub)
	ctx := WithClientIP(e.ctx, "203.0.113.9")

	// e-mail + password
	r, err := a.Register(ctx, e.email(), "pass12345", "", toLower(code))
	if err != nil {
		t.Fatal(err)
	}
	if partner, ref := e.attribution(e.userIDByPublic(r.User.PublicID)); partner != sub || ref {
		t.Fatalf("register: partner=%d referrer=%v", partner, ref)
	}

	// OAuth (new user)
	o := NewOAuthService(e.pool, billing.New(e.pool), a, nil)
	or, err := o.loginOrRegister(ctx, "google", &oauthIdentity{ID: e.email(), Email: e.email(), Name: "g"}, code)
	if err != nil {
		t.Fatal(err)
	}
	if partner, _ := e.attribution(e.userIDByPublic(or.User.PublicID)); partner != sub {
		t.Fatalf("oauth: partner=%d", partner)
	}

	// e-mail code (needs Redis for the stored code)
	if url := os.Getenv("PARTNER_TEST_REDIS_URL"); url != "" {
		cc, err := cache.New(url)
		if err != nil {
			t.Fatal(err)
		}
		otp := NewEmailOTPService(a, nil, cc, nil)
		mail := e.email()
		if err := cc.SetTemp(e.ctx, "email_otp:"+mail, "123456", time.Minute); err != nil {
			t.Fatal(err)
		}
		res, err := otp.VerifyAndLogin(ctx, mail, "123456", code)
		if err != nil || !res.IsNewUser {
			t.Fatalf("otp: %+v %v", res, err)
		}
		if partner, _ := e.attribution(e.userIDByPublic(res.User.PublicID)); partner != sub {
			t.Fatalf("otp: partner=%d", partner)
		}
	} else {
		t.Log("PARTNER_TEST_REDIS_URL not set; e-mail code path skipped")
	}

	// A 6-digit referral code still records a referrer and no partner.
	var refCode string
	refUser, _ := e.user()
	e.pool.QueryRow(e.ctx, `SELECT referral_code FROM users WHERE id=$1`, refUser).Scan(&refCode)
	r2, err := a.Register(ctx, e.email(), "pass12345", "", refCode)
	if err != nil {
		t.Fatal(err)
	}
	if partner, ref := e.attribution(e.userIDByPublic(r2.User.PublicID)); partner != 0 || !ref {
		t.Fatalf("referral: partner=%d referrer=%v", partner, ref)
	}

	// A disabled code or a stopped partner is rejected like an unknown referral code.
	if err := e.svc.StopPartner(e.ctx, sub, PartnerStopNormal); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Register(ctx, e.email(), "pass12345", "", code); err == nil || err.Error() != "推荐码无效" {
		t.Fatalf("stopped partner code: %v", err)
	}
}

func TestSignupFlagsIPBursts(t *testing.T) {
	e := newPartnerEnv(t)
	a := e.auth()
	p, _ := e.top(3000)
	code := e.code(p)
	ctx := WithClientIP(e.ctx, fmt.Sprintf("198.51.100.%d", partnerTestSeq.Add(1)%250))
	flagged := func() int {
		var n int
		e.pool.QueryRow(e.ctx, `SELECT count(*) FROM partner_attributions WHERE partner_id=$1 AND flagged`, p).Scan(&n)
		return n
	}
	for i := 0; i < 3; i++ {
		if _, err := a.Register(ctx, e.email(), "pass12345", "", code); err != nil {
			t.Fatal(err)
		}
	}
	if flagged() != 0 {
		t.Fatal("three sign-ups must not be flagged")
	}
	for i := 0; i < 2; i++ {
		if _, err := a.Register(ctx, e.email(), "pass12345", "", code); err != nil {
			t.Fatal(err)
		}
	}
	if flagged() != 5 {
		t.Fatalf("flagged=%d want 5", flagged())
	}
}

func TestPartnerBackfill(t *testing.T) {
	e := newPartnerEnv(t)
	p, _ := e.top(3000)
	code := e.code(p)

	fresh, _ := e.user()
	if st, _ := e.svc.BackfillStatus(e.ctx, fresh); !st.Eligible {
		t.Fatal("fresh user should be eligible")
	}
	if err := e.svc.Backfill(e.ctx, fresh, toLower(code)); err != nil {
		t.Fatal(err)
	}
	if partner, _ := e.attribution(fresh); partner != p {
		t.Fatalf("backfill partner=%d", partner)
	}
	wantUserError(t, e.svc.Backfill(e.ctx, fresh, code))

	paid, _ := e.user()
	if _, err := e.pool.Exec(e.ctx, `INSERT INTO orders (order_no, user_id, amount, status, paid_at) VALUES ($1,$2,10,'paid',now())`,
		fmt.Sprintf("ord_pt_%d_%d", time.Now().UnixNano(), partnerTestSeq.Add(1)), paid); err != nil {
		t.Fatal(err)
	}
	wantUserError(t, e.svc.Backfill(e.ctx, paid, code))

	late, _ := e.user()
	e.clock = time.Now().UTC().Add(25 * time.Hour)
	if st, _ := e.svc.BackfillStatus(e.ctx, late); st.Eligible {
		t.Fatal("late user should not be eligible")
	}
	wantUserError(t, e.svc.Backfill(e.ctx, late, code))
}
