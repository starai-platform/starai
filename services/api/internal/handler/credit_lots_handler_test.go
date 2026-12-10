package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/starai/api/internal/billing"
)

func TestParseCreditExpiry(t *testing.T) {
	day, err := parseCreditExpiry("2027-01-31")
	if err != nil || day.Format(time.RFC3339) != "2027-01-31T23:59:59Z" {
		t.Fatalf("date expiry = %v, %v", day, err)
	}
	exact, err := parseCreditExpiry("2027-01-31T10:00:00+09:00")
	if err != nil || !exact.Equal(time.Date(2027, 1, 31, 1, 0, 0, 0, time.UTC)) {
		t.Fatalf("RFC3339 expiry = %v, %v", exact, err)
	}
	if _, err := parseCreditExpiry("next week"); err == nil {
		t.Fatal("accepted invalid expiry")
	}
}

func TestWalletCreditsAndAdminCreditLotsEndpoints(t *testing.T) {
	dsn := os.Getenv("LEDGER_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set LEDGER_TEST_DATABASE_URL to a migrated test database")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var user int64
	if err := pool.QueryRow(ctx, `
		INSERT INTO users (public_id, referral_code, member_level_id)
		VALUES ($1, $2, (SELECT id FROM member_levels ORDER BY id LIMIT 1)) RETURNING id`,
		fmt.Sprintf("ch%d", time.Now().UnixNano()), fmt.Sprintf("%06d", time.Now().UnixNano()%900000+100000)).Scan(&user); err != nil {
		t.Fatal(err)
	}
	b := billing.New(pool)
	expires := time.Now().Add(72 * time.Hour)
	if _, err := b.Grant(ctx, billing.GrantInput{UserID: user, Amount: 40, Source: billing.SourceSignupBonus, ExpiresAt: &expires, TxType: "signup_bonus"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Grant(ctx, billing.GrantInput{UserID: user, Amount: 100, Source: billing.SourceCard, NoExpiry: true, TxType: "card_recharge"}); err != nil {
		t.Fatal(err)
	}
	h := &Handler{billing: b}
	gin.SetMode(gin.TestMode)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/wallet/credits", nil)
	c.Set("user_id", user)
	h.GetWalletCredits(c)
	var resp struct {
		Data billing.CreditSummary `json:"data"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &resp) != nil {
		t.Fatalf("credits response %d: %s", w.Code, w.Body.String())
	}
	if resp.Data.Available != 140 || resp.Data.NextExpiryValue != 40 || resp.Data.BySource["card"] != 100 || len(resp.Data.Lots) != 2 {
		t.Fatalf("credits = %+v", resp.Data)
	}

	w = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/admin/users/x/credit-lots", nil)
	c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(user)}}
	h.AdminListUserCreditLots(c)
	var lots struct {
		Data struct {
			Items []billing.CreditLot `json:"items"`
		} `json:"data"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &lots) != nil || len(lots.Data.Items) != 2 {
		t.Fatalf("admin lots response %d: %s", w.Code, w.Body.String())
	}
}
