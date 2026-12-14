package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/starai/api/internal/middleware"
	"github.com/starai/api/internal/service"
)

const partnerAdminSecret = "partner-admin-test-secret"

func (e *partnerHandlerEnv) router() *gin.Engine {
	e.h.cfg.AdminJWT = partnerAdminSecret
	r := gin.New()
	e.h.RegisterRoutes(r)
	return r
}

func (e *partnerHandlerEnv) adminToken(role string) (string, int64) {
	e.t.Helper()
	var id int64
	if err := e.pool.QueryRow(e.ctx, `SELECT id FROM admin_users ORDER BY id LIMIT 1`).Scan(&id); err != nil {
		e.t.Fatal(err)
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, middleware.AdminClaims{AdminID: id, Email: "admin@test", Role: role,
		RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}})
	s, err := tok.SignedString([]byte(partnerAdminSecret))
	if err != nil {
		e.t.Fatal(err)
	}
	return s, id
}

func call(r *gin.Engine, token, method, path string, body any) (int, map[string]any, []byte) {
	var reader *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out, w.Body.Bytes()
}

func (e *partnerHandlerEnv) logCount(action, target string) int {
	var n int
	e.pool.QueryRow(e.ctx, `SELECT count(*) FROM admin_operation_logs WHERE action=$1 AND target_id=$2`, action, target).Scan(&n)
	return n
}

func TestPartnerAdminEndpoints(t *testing.T) {
	e := newPartnerHandlerEnv(t)
	r := e.router()
	super, _ := e.adminToken("super_admin")
	operator, _ := e.adminToken("operator")
	_, pub := e.user("ad")

	// Non-super admins cannot write.
	for _, w := range []struct{ method, path string }{
		{http.MethodPost, "/admin/api/partners"}, {http.MethodPost, "/admin/api/partner-refunds"},
		{http.MethodPut, "/admin/api/partner-settings"}, {http.MethodPost, "/admin/api/partner-statements/run"},
	} {
		if code, _, _ := call(r, operator, w.method, w.path, map[string]any{}); code != http.StatusForbidden {
			t.Fatalf("operator %s %s: %d", w.method, w.path, code)
		}
	}
	if code, _, _ := call(r, operator, http.MethodGet, "/admin/api/partners", nil); code != 200 {
		t.Fatalf("operator read: %d", code)
	}

	// Open, change rate, adjust, stop: each is logged.
	code, out, _ := call(r, super, http.MethodPost, "/admin/api/partners", map[string]any{"account": pub, "name": "渠道A", "rate_percent": 30})
	if code != 200 {
		t.Fatalf("create: %d %v", code, out)
	}
	aPub := dataOf(out)["public_id"].(string)
	if e.logCount("create_partner", aPub) != 1 {
		t.Fatal("create not logged")
	}
	if code, out, _ := call(r, super, http.MethodPatch, "/admin/api/partners/"+aPub+"/rate", map[string]any{"rate_percent": 25}); code != 200 {
		t.Fatalf("rate: %d %v", code, out)
	}
	var detail string
	e.pool.QueryRow(e.ctx, `SELECT detail::text FROM admin_operation_logs WHERE action='update_partner_rate' AND target_id=$1`, aPub).Scan(&detail)
	if !strings.Contains(detail, `"old_percent": 30`) || !strings.Contains(detail, `"new_percent": 25`) {
		t.Fatalf("rate log detail %s", detail)
	}
	if code, _, _ := call(r, super, http.MethodPost, "/admin/api/partners/"+aPub+"/adjustments", map[string]any{"amount": 5}); code != http.StatusBadRequest {
		t.Fatalf("adjust without reason: %d", code)
	}
	if code, _, _ := call(r, super, http.MethodPost, "/admin/api/partners/"+aPub+"/adjustments", map[string]any{"amount": 5, "reason": "补发"}); code != 200 || e.logCount("adjust_partner", aPub) != 1 {
		t.Fatalf("adjust: %d", code)
	}
	if code, out, _ := call(r, super, http.MethodGet, "/admin/api/partners?search="+pub, nil); code != 200 || dataOf(out)["total"] != 1.0 {
		t.Fatalf("search by account: %d %v", code, out)
	}

	// Refund registration and statement export/approval.
	aID := e.partnerID(aPub)
	codeRow, err := e.svc.CreateCode(e.ctx, aID, "", "")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := e.user("cu")
	e.pool.Exec(e.ctx, `INSERT INTO partner_attributions (user_id, partner_id, code_id) VALUES ($1,$2,$3)`, u, aID, codeRow.ID)
	order, err := e.h.payment.CreateMockOrder(e.ctx, u, 60, "mock")
	if err != nil {
		t.Fatal(err)
	}
	if code, out, _ := call(r, super, http.MethodPost, "/admin/api/partner-refunds", map[string]any{"order_no": order.OrderNo, "amount": 20, "note": "客户退款"}); code != 200 {
		t.Fatalf("refund: %d %v", code, out)
	}
	if e.logCount("register_partner_refund", order.OrderNo) != 1 {
		t.Fatal("refund not logged")
	}
	stmtPub := fmt.Sprintf("pst_a%d", time.Now().UnixNano())
	var stmtID int64
	e.pool.QueryRow(e.ctx, `INSERT INTO partner_statements (public_id, partner_id, period, commission_total, settle_amount, status)
		VALUES ($1,$2,'2002-02-01',10,10,'pending_approval') RETURNING id`, stmtPub, aID).Scan(&stmtID)
	e.pool.Exec(e.ctx, `UPDATE partner_commissions SET status='settled', statement_id=$1 WHERE order_no=$2`, stmtID, order.OrderNo)
	code, _, raw := call(r, operator, http.MethodGet, "/admin/api/partner-statements/"+stmtPub+"/export", nil)
	csv := string(raw)
	if code != 200 || !strings.Contains(csv, "订单号") || !strings.Contains(csv, order.OrderNo) || !strings.Contains(csv, "15.00,5.00,10.00") {
		t.Fatalf("csv %d:\n%s", code, csv)
	}
	if code, _, _ := call(r, super, http.MethodPost, "/admin/api/partner-statements/"+stmtPub+"/approve", nil); code != 200 || e.logCount("approve_partner_statement", stmtPub) != 1 {
		t.Fatalf("approve: %d", code)
	}

	// Settings: validation and log.
	if code, _, _ := call(r, super, http.MethodPut, "/admin/api/partner-settings", map[string]any{"default_rate_percent": 30, "settlement_day": 29}); code != http.StatusBadRequest {
		t.Fatalf("settlement day 29: %d", code)
	}
	old, _ := e.svc.Settings(e.ctx)
	defer e.svc.UpdateSettings(e.ctx, old)
	if code, _, _ := call(r, super, http.MethodPut, "/admin/api/partner-settings", map[string]any{"default_rate_percent": 28, "settlement_day": 5}); code != 200 {
		t.Fatalf("settings: %d", code)
	}
	if st, _ := e.svc.Settings(e.ctx); st.DefaultRateBP != 2800 || st.SettlementDay != 5 {
		t.Fatalf("settings saved %+v", st)
	}

	if code, _, _ := call(r, super, http.MethodPost, "/admin/api/partners/"+aPub+"/stop", map[string]any{"stop_type": service.PartnerStopNormal}); code != 200 || e.logCount("stop_partner", aPub) != 1 {
		t.Fatalf("stop: %d", code)
	}
}
