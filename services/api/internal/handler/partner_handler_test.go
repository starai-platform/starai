package handler

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/starai/api/internal/billing"
	"github.com/starai/api/internal/config"
	"github.com/starai/api/internal/service"
)

type partnerHandlerEnv struct {
	t    *testing.T
	ctx  context.Context
	h    *Handler
	pool *pgxpool.Pool
	svc  *service.PartnerService
	seq  int
}

func newPartnerHandlerEnv(t *testing.T) *partnerHandlerEnv {
	t.Helper()
	dsn := os.Getenv("PARTNER_TEST_DATABASE_URL")
	if dsn == "" {
		dsn = os.Getenv("SUBSCRIPTION_TEST_DATABASE_URL")
	}
	if dsn == "" {
		t.Skip("set PARTNER_TEST_DATABASE_URL to a migrated test database")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	gin.SetMode(gin.TestMode)
	b := billing.New(pool)
	svc := service.NewPartnerService(pool)
	h := &Handler{cfg: &config.Config{AppEnv: "test"}, billing: b, payment: service.NewPaymentService(pool, b),
		admin: service.NewAdminService(pool, b, "partner-handler-test-key")}
	h.SetPartners(svc)
	return &partnerHandlerEnv{t: t, ctx: context.Background(), h: h, pool: pool, svc: svc}
}

// user creates a user with an e-mail identity "<prefix>NNN@gmail.com".
func (e *partnerHandlerEnv) user(prefix string) (int64, string) {
	e.t.Helper()
	e.seq++
	n := time.Now().UnixNano()%1e12 + int64(e.seq)
	pub := fmt.Sprintf("hu%d", n)
	var id int64
	if err := e.pool.QueryRow(e.ctx, `INSERT INTO users (public_id, nickname, referral_code, member_level_id)
		VALUES ($1,$1,$2,(SELECT id FROM member_levels ORDER BY id LIMIT 1)) RETURNING id`,
		pub, fmt.Sprintf("%06d", n%900000+100000)).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	e.pool.Exec(e.ctx, `INSERT INTO auth_identities (user_id, provider, identifier, verified) VALUES ($1,'email',$2,true)`, id, fmt.Sprintf("%s%d@gmail.com", prefix, n))
	return id, pub
}

func (e *partnerHandlerEnv) partnerID(pub string) int64 {
	var id int64
	e.pool.QueryRow(e.ctx, `SELECT id FROM partners WHERE public_id=$1`, pub).Scan(&id)
	return id
}

func dataOf(out map[string]any) map[string]any {
	d, _ := out["data"].(map[string]any)
	return d
}

func TestPartnerEndpointsAccess(t *testing.T) {
	e := newPartnerHandlerEnv(t)
	plain, _ := e.user("zz")
	if code, out := (planCall{method: http.MethodGet, path: "/api/partner/me", userID: plain}).run(e.h.PartnerMe); code != 200 || dataOf(out)["is_partner"] != false {
		t.Fatalf("plain me: %d %v", code, out)
	}
	if code, _ := (planCall{method: http.MethodGet, path: "/api/partner/codes", userID: plain}).run(e.h.PartnerCodes); code != http.StatusForbidden {
		t.Fatalf("plain codes: %d", code)
	}

	aUser, aPub := e.user("aa")
	a, err := e.svc.CreateTopPartner(e.ctx, aPub, "A", 3000)
	if err != nil {
		t.Fatal(err)
	}
	// Level-1 creates two level-2 partners through the API.
	create := planCall{method: http.MethodPost, path: "/api/partner/subs", userID: aUser, body: map[string]any{"name": "B", "rate_percent": 15}}
	code, out := create.run(e.h.PartnerCreateSub)
	if code != 200 {
		t.Fatalf("create sub: %d %v", code, out)
	}
	bPub := dataOf(out)["public_id"].(string)
	create.body = map[string]any{"name": "C", "rate_percent": 10}
	_, out = create.run(e.h.PartnerCreateSub)
	cPub := dataOf(out)["public_id"].(string)
	create.body = map[string]any{"name": "D", "rate_percent": 31}
	if code, _ := create.run(e.h.PartnerCreateSub); code != http.StatusBadRequest {
		t.Fatalf("rate above parent: %d", code)
	}

	// B binds an account through an invite.
	code, out = (planCall{method: http.MethodPost, userID: aUser, path: "/x", params: gin.Params{{Key: "id", Value: bPub}}}).run(e.h.PartnerSubInvite)
	if code != 200 {
		t.Fatalf("invite: %d %v", code, out)
	}
	token := dataOf(out)["token"].(string)
	bUser, _ := e.user("bb")
	if code, out := (planCall{method: http.MethodPost, path: "/api/partner/invites/accept", userID: bUser, body: map[string]any{"token": token}}).run(e.h.PartnerAcceptInvite); code != 200 {
		t.Fatalf("accept: %d %v", code, out)
	}

	// B's own view carries its rate only; it cannot read C or manage level-2 partners.
	_, out = (planCall{method: http.MethodGet, path: "/api/partner/me", userID: bUser}).run(e.h.PartnerMe)
	me := dataOf(out)["partner"].(map[string]any)
	if me["rate_percent"] != 15.0 || dataOf(out)["can_manage"] != false || strings.Contains(fmt.Sprint(out), "3000") {
		t.Fatalf("level-2 me: %v", out)
	}
	if code, _ := (planCall{method: http.MethodGet, path: "/api/partner/codes?partner=" + cPub, userID: bUser}).run(e.h.PartnerCodes); code != http.StatusForbidden {
		t.Fatalf("level-2 reading sibling codes: %d", code)
	}
	if code, _ := (planCall{method: http.MethodGet, path: "/api/partner/subs", userID: bUser}).run(e.h.PartnerSubs); code != http.StatusForbidden {
		t.Fatalf("level-2 listing subs: %d", code)
	}

	// Statements: A may open B's, B may not open C's.
	stmt := func(partner string) string {
		pub := fmt.Sprintf("pst_h%d", time.Now().UnixNano())
		if _, err := e.pool.Exec(e.ctx, `INSERT INTO partner_statements (public_id, partner_id, period, status) VALUES ($1,$2,'2001-01-01','posted')`, pub, e.partnerID(partner)); err != nil {
			t.Fatal(err)
		}
		return pub
	}
	bStmt, cStmt := stmt(bPub), stmt(cPub)
	if code, _ := (planCall{method: http.MethodGet, userID: aUser, params: gin.Params{{Key: "id", Value: bStmt}}, path: "/x"}).run(e.h.PartnerStatement); code != 200 {
		t.Fatalf("level-1 reading level-2 statement: %d", code)
	}
	if code, _ := (planCall{method: http.MethodGet, userID: bUser, params: gin.Params{{Key: "id", Value: cStmt}}, path: "/x"}).run(e.h.PartnerStatement); code != http.StatusForbidden {
		t.Fatalf("level-2 reading sibling statement: %d", code)
	}

	// User list is masked.
	code0 := e.svc
	c0, err := code0.CreateCode(e.ctx, e.partnerID(a.PublicID), "", "")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := e.user("ab")
	e.pool.Exec(e.ctx, `INSERT INTO partner_attributions (user_id, partner_id, code_id) VALUES ($1,$2,$3)`, u, e.partnerID(a.PublicID), c0.ID)
	_, out = (planCall{method: http.MethodGet, path: "/api/partner/users", userID: aUser}).run(e.h.PartnerUsers)
	items, _ := dataOf(out)["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["user"] != "ab***@gmail.com" || items[0].(map[string]any)["user_public_id"] != nil {
		t.Fatalf("users: %v", out)
	}

	// A stopped partner can read but not write.
	if err := e.svc.StopPartner(e.ctx, e.partnerID(a.PublicID), service.PartnerStopNormal); err != nil {
		t.Fatal(err)
	}
	if code, _ := (planCall{method: http.MethodPost, path: "/api/partner/codes", userID: aUser, body: map[string]any{}}).run(e.h.PartnerCreateCode); code != http.StatusBadRequest {
		t.Fatalf("stopped partner write: %d", code)
	}
	if code, _ := (planCall{method: http.MethodGet, path: "/api/partner/balance", userID: aUser}).run(e.h.PartnerBalance); code != 200 {
		t.Fatalf("stopped partner read: %d", code)
	}
}
