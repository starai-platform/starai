package handler

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/starai/api/internal/billing"
	"github.com/starai/api/internal/service"
)

const testWebhookSecret = "whsec_subscription_handler_test"

func subscriptionHandlerEnv(t *testing.T) (*Handler, *pgxpool.Pool) {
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
	// The webhook secret lives in system_configs; restore whatever was there afterwards.
	var previous []byte
	hadPrevious := pool.QueryRow(ctx, `SELECT value FROM system_configs WHERE key='stripe_webhook_secret'`).Scan(&previous) == nil
	if _, err := pool.Exec(ctx, `
		INSERT INTO system_configs (key, value, updated_at) VALUES ('stripe_webhook_secret', to_jsonb($1::text), now())
		ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value`, testWebhookSecret); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if hadPrevious {
			_, _ = pool.Exec(context.Background(), `UPDATE system_configs SET value=$1 WHERE key='stripe_webhook_secret'`, previous)
		} else {
			_, _ = pool.Exec(context.Background(), `DELETE FROM system_configs WHERE key='stripe_webhook_secret'`)
		}
	})
	b := billing.New(pool)
	payment := service.NewPaymentService(pool, b)
	return &Handler{billing: b, payment: payment, subscriptions: service.NewSubscriptionService(pool, b, payment, "")}, pool
}

func signedStripeRequest(t *testing.T, raw []byte, secret string) *http.Request {
	t.Helper()
	ts := time.Now().Unix()
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "%d.", ts)
	mac.Write(raw)
	req := httptest.NewRequest(http.MethodPost, "/api/payment/webhooks/stripe", bytes.NewReader(raw))
	req.Header.Set("Stripe-Signature", fmt.Sprintf("t=%d,v1=%s", ts, hex.EncodeToString(mac.Sum(nil))))
	return req
}

func runWebhook(h *Handler, req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = req
	h.StripePaymentWebhook(c)
	return w
}

func TestSubscriptionWebhookRouting(t *testing.T) {
	h, pool := subscriptionHandlerEnv(t)
	gin.SetMode(gin.TestMode)
	eventID := fmt.Sprintf("evt_handler_%d", time.Now().UnixNano())
	raw, _ := json.Marshal(map[string]any{"id": eventID, "type": "invoice.paid", "data": map[string]any{"object": map[string]any{"id": "in_missing"}}})

	// A bad signature is rejected before anything is recorded.
	if w := runWebhook(h, signedStripeRequest(t, raw, "whsec_wrong")); w.Code != http.StatusBadRequest {
		t.Fatalf("bad signature answered %d: %s", w.Code, w.Body.String())
	}
	var count int
	if err := pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM stripe_events WHERE event_id=$1`, eventID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("rejected event recorded: %d %v", count, err)
	}

	// A valid event that cannot be processed (no Stripe key in the test database) answers
	// 500, so Stripe retries, and is recorded as failed.
	if w := runWebhook(h, signedStripeRequest(t, raw, testWebhookSecret)); w.Code != http.StatusInternalServerError {
		t.Fatalf("processing failure answered %d: %s", w.Code, w.Body.String())
	}
	var result string
	if err := pool.QueryRow(context.Background(), `SELECT result FROM stripe_events WHERE event_id=$1`, eventID).Scan(&result); err != nil || result != "failed" {
		t.Fatalf("event result = %q, %v", result, err)
	}

	// One-time payment events keep going to the recharge flow and are not recorded here.
	paymentEvent := fmt.Sprintf("evt_payment_%d", time.Now().UnixNano())
	rawPayment, _ := json.Marshal(map[string]any{"id": paymentEvent, "type": "checkout.session.completed",
		"data": map[string]any{"object": map[string]any{"id": "cs_x", "mode": "payment", "payment_status": "paid"}}})
	runWebhook(h, signedStripeRequest(t, rawPayment, testWebhookSecret))
	if err := pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM stripe_events WHERE event_id=$1`, paymentEvent).Scan(&count); err != nil || count != 0 {
		t.Fatalf("payment event routed to subscriptions: %d %v", count, err)
	}
}

func TestSubscriptionPlansAndMeEndpoints(t *testing.T) {
	h, pool := subscriptionHandlerEnv(t)
	gin.SetMode(gin.TestMode)
	ctx := context.Background()
	tag := fmt.Sprintf("h%d", time.Now().UnixNano())
	// Plans are inserted directly: saving through the service would validate with Stripe.
	var enabledID, disabledID int64
	if err := pool.QueryRow(ctx, `INSERT INTO subscription_plans (code, name, billing_interval, monthly_credits, is_enabled) VALUES ($1,'On','month',1000,true) RETURNING id`, tag+"-on").Scan(&enabledID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO subscription_plans (code, name, billing_interval, monthly_credits, is_enabled) VALUES ($1,'Off','month',1000,false) RETURNING id`, tag+"-off").Scan(&disabledID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO subscription_plan_prices (plan_id, currency, stripe_price_id, unit_amount) VALUES ($1,'JPY',$2,980)`, enabledID, "price_"+tag); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM subscription_plans WHERE id IN ($1,$2)`, enabledID, disabledID)
	})

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/subscription-plans", nil)
	h.ListSubscriptionPlans(c)
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, tag+"-on") || strings.Contains(body, tag+"-off") || strings.Contains(body, "price_"+tag) {
		t.Fatalf("plans response %d: %s", w.Code, body)
	}

	var user int64
	if err := pool.QueryRow(ctx, `
		INSERT INTO users (public_id, referral_code, member_level_id)
		VALUES ($1, $2, (SELECT id FROM member_levels ORDER BY id LIMIT 1)) RETURNING id`,
		fmt.Sprintf("sh%d", time.Now().UnixNano()%1e12), fmt.Sprintf("%06d", time.Now().UnixNano()%900000+100000)).Scan(&user); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/subscriptions/me", nil)
	c.Set("user_id", user)
	h.GetMySubscription(c)
	var me struct {
		Data struct {
			Subscription *json.RawMessage `json:"subscription"`
			HasOpen      bool             `json:"has_open_subscription"`
			Locked       string           `json:"locked_currency"`
		} `json:"data"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &me) != nil || me.Data.Subscription != nil || me.Data.HasOpen || me.Data.Locked != "" {
		t.Fatalf("me response %d: %s", w.Code, w.Body.String())
	}

	// Checkout needs a plan code.
	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/subscriptions/checkout", strings.NewReader(`{"currency":"JPY"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("user_id", user)
	h.StartSubscriptionCheckout(c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("checkout without plan answered %d", w.Code)
	}
}

func TestRequestSiteBasePrefersOrigin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "http://api.internal:8080/api/subscriptions/checkout", nil)
	c.Request.Header.Set("Origin", "https://starai.example.com")
	if got := requestSiteBase(c); got != "https://starai.example.com" {
		t.Fatalf("origin base = %s", got)
	}
	c.Request.Header.Del("Origin")
	c.Request.Header.Set("X-Forwarded-Proto", "https")
	c.Request.Header.Set("X-Forwarded-Host", "starai.example.com")
	if got := requestSiteBase(c); got != "https://starai.example.com" {
		t.Fatalf("forwarded base = %s", got)
	}
}
