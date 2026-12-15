package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/starai/api/internal/billing"
	"github.com/starai/api/internal/config"
	"github.com/starai/api/internal/service"
)

func planHandlerEnv(t *testing.T) (*Handler, *pgxpool.Pool) {
	t.Helper()
	dsn := os.Getenv("SUBSCRIPTION_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set SUBSCRIPTION_TEST_DATABASE_URL to a migrated test database")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	gin.SetMode(gin.TestMode)
	b := billing.New(pool)
	payment := service.NewPaymentService(pool, b)
	return &Handler{
		cfg: &config.Config{AppEnv: "test"}, billing: b, payment: payment,
		wallet: service.NewWalletService(pool, b), ops: service.NewOpsService(pool, b, "plan-handler-test-key"),
		admin:         service.NewAdminService(pool, b, "plan-handler-test-key"),
		subscriptions: service.NewSubscriptionService(pool, b, payment, ""),
		entitlements:  service.NewEntitlementService(pool),
	}, pool
}

type planCall struct {
	method string
	path   string
	body   any
	userID int64
	params gin.Params
}

func (pc planCall) run(handle gin.HandlerFunc) (int, map[string]any) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	var reader io.Reader
	if pc.body != nil {
		raw, _ := json.Marshal(pc.body)
		reader = bytes.NewReader(raw)
	}
	c.Request = httptest.NewRequest(pc.method, pc.path, reader)
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = pc.params
	if pc.userID > 0 {
		c.Set("user_id", pc.userID)
	}
	handle(c)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestPlanEndpoints(t *testing.T) {
	h, pool := planHandlerEnv(t)
	ctx := context.Background()
	tag := fmt.Sprintf("h%d", time.Now().UnixNano())

	// Admin: invalid plans are rejected, valid ones are saved.
	save := planCall{method: http.MethodPost, path: "/admin/api/subscription-plans"}
	save.body = map[string]any{"code": tag + "-on", "name": "On", "monthly_credits": 0, "monthly_price": 10}
	if code, out := save.run(h.AdminUpsertSubscriptionPlan); code != http.StatusBadRequest {
		t.Fatalf("invalid plan answered %d: %v", code, out)
	}
	save.body = map[string]any{"code": tag + "-on", "name": "On", "tier_rank": 1, "monthly_credits": 1000, "monthly_price": 10, "is_enabled": true}
	if code, out := save.run(h.AdminUpsertSubscriptionPlan); code != http.StatusOK {
		t.Fatalf("save answered %d: %v", code, out)
	}
	save.body = map[string]any{"code": tag + "-off", "name": "Off", "tier_rank": 2, "monthly_credits": 2000, "monthly_price": 20, "annual_price": 200, "is_enabled": false}
	if code, out := save.run(h.AdminUpsertSubscriptionPlan); code != http.StatusOK {
		t.Fatalf("save answered %d: %v", code, out)
	}

	// The public list shows enabled plans only, with the payment currency and default tiers.
	code, out := planCall{method: http.MethodGet, path: "/api/subscription-plans"}.run(h.ListSubscriptionPlans)
	data, _ := out["data"].(map[string]any)
	if code != http.StatusOK || data["currency"] == "" {
		t.Fatalf("plans answered %d: %v", code, out)
	}
	seen := map[string]bool{}
	items, _ := data["items"].([]any)
	for _, item := range items {
		plan, _ := item.(map[string]any)
		seen[fmt.Sprint(plan["code"])] = true
	}
	if !seen[tag+"-on"] || seen[tag+"-off"] {
		t.Fatalf("listed plans = %v", seen)
	}
	tiers, _ := data["default_tiers"].(map[string]any)
	freeTier, _ := tiers["free"].(map[string]any)
	rechargeTier, _ := tiers["recharge"].(map[string]any)
	if freeTier["max_resolution"] == nil || freeTier["max_concurrent_jobs"] == nil {
		t.Fatalf("default free tier missing: %v", tiers)
	}
	if rechargeTier["max_resolution"] == nil || rechargeTier["max_concurrent_jobs"] == nil {
		t.Fatalf("default recharge tier missing: %v", tiers)
	}

	var user int64
	if err := pool.QueryRow(ctx, `
		INSERT INTO users (public_id, referral_code, member_level_id)
		VALUES ($1, $2, (SELECT id FROM member_levels ORDER BY id LIMIT 1)) RETURNING id`,
		"ph"+tag[1:13], fmt.Sprintf("%06d", time.Now().UnixNano()/1000%900000+100000)).Scan(&user); err != nil {
		t.Fatal(err)
	}
	code, out = planCall{method: http.MethodGet, path: "/api/subscriptions/me", userID: user}.run(h.GetMySubscription)
	data, _ = out["data"].(map[string]any)
	preview, _ := data["preview"].(map[string]any)
	payments, isList := data["payments"].([]any)
	if code != http.StatusOK || data["current"] != nil || preview["extends"] != false || !isList || len(payments) != 0 {
		t.Fatalf("my plan answered %d: %v", code, out)
	}

	// Malformed requests.
	if code, _ := (planCall{method: http.MethodPost, path: "/api/subscriptions/orders", body: map[string]any{}, userID: user}).run(h.CreateSubscriptionOrder); code != http.StatusBadRequest {
		t.Fatalf("order without plan answered %d", code)
	}
	if code, _ := (planCall{method: http.MethodPost, path: "/api/subscriptions/upgrade-orders", body: map[string]any{}, userID: user}).run(h.CreateSubscriptionUpgradeOrder); code != http.StatusBadRequest {
		t.Fatalf("upgrade without plan answered %d", code)
	}
	// Orders follow the recharge rule: online payment must be enabled.
	var enabled bool
	_ = pool.QueryRow(ctx, `SELECT COALESCE((SELECT value::text = 'true' FROM system_configs WHERE key='payment_enabled'), false)`).Scan(&enabled)
	order := planCall{method: http.MethodPost, path: "/api/subscriptions/orders", body: map[string]any{"plan_code": tag + "-on", "term": "month"}, userID: user}
	code, out = order.run(h.CreateSubscriptionOrder)
	if !enabled && code != http.StatusForbidden {
		t.Fatalf("order with payment disabled answered %d: %v", code, out)
	}
	if enabled && code != http.StatusCreated {
		t.Fatalf("mock order answered %d: %v", code, out)
	}

	// Admin purchase list and detail.
	if code, _ := (planCall{method: http.MethodGet, path: "/admin/api/subscriptions?status=bogus"}).run(h.AdminListSubscriptions); code != http.StatusBadRequest {
		t.Fatalf("unknown status answered %d", code)
	}
	if code, out := (planCall{method: http.MethodGet, path: "/admin/api/subscriptions?status=all"}).run(h.AdminListSubscriptions); code != http.StatusOK {
		t.Fatalf("purchase list answered %d: %v", code, out)
	}
	missing := planCall{method: http.MethodGet, path: "/admin/api/subscriptions/plp_missing", params: gin.Params{{Key: "id", Value: "plp_missing"}}}
	if code, _ := missing.run(h.AdminGetSubscription); code != http.StatusNotFound {
		t.Fatalf("missing purchase answered %d", code)
	}
}
