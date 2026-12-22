package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func exampleForm() FormDesign {
	return FormDesign{SchemaVersion: 1, Title: "活动报名", Rules: FormRules{Access: "login", UniqueBy: []string{"user_id"}, Capacity: 1, ShowRemaining: true}, Blocks: []FormBlock{
		{ID: "intro", Type: "description", Label: "活动说明"},
		{ID: "name", Type: "text", Label: "称呼", Required: true, MaxLength: 30},
		{ID: "choice", Type: "radio", Label: "方向", Required: true, Options: []FormOption{{ID: "a", Label: "短片"}, {ID: "b", Label: "漫剧"}}},
		{ID: "agree", Type: "consent", Label: "条款", Required: true, URL: "/terms"},
	}}
}

func TestFormValidation(t *testing.T) {
	d := exampleForm()
	if err := d.validate(true); err != nil {
		t.Fatal(err)
	}
	for _, link := range []string{"https://x.invalid/abc", "/terms", "/f/abc?source=ok"} {
		if !validFormLink(link, false) {
			t.Error(link)
		}
	}
	for _, link := range []string{"//x.invalid", "https://a@x.invalid", "/%2fx.invalid", "javascript:alert(1)", "http://example.com", "/%5cx", "/%0ax"} {
		if validFormLink(link, false) {
			t.Error(link)
		}
	}
	for _, link := range []string{"http://localhost:9000/cover.webp", "/images/test.png", "https://x.invalid/f.jpg"} {
		if !validFormLink(link, true) {
			t.Error(link)
		}
	}
	for _, value := range []string{"=A1", "+8", "-1", "  @foo", "\tformula", "01234", "＋1"} {
		if !strings.HasPrefix(safeFormCSV(value), "'") {
			t.Error(value)
		}
	}
	for _, test := range []struct {
		block     FormBlock
		bad, good any
	}{
		{FormBlock{Type: "date", Min: "2026-01-01", Max: "2026-02-01"}, "2026-02-02", "2026-01-01"},
		{FormBlock{Type: "number", Min: float64(1), Max: float64(3), Integer: true}, "1.5", "3"},
		{FormBlock{Type: "phone"}, "112", "+86 139-1234-5678"},
		{FormBlock{Type: "email"}, "not.email", "a@example.com"},
		{FormBlock{Type: "checkbox", Options: []FormOption{{ID: "a"}, {ID: "b"}}}, []any{"a", "a"}, []any{"b"}},
		{FormBlock{Type: "consent", Required: true}, false, true},
	} {
		if _, e := test.block.answer(test.bad); e == nil {
			t.Errorf("accepted invalid %s", test.block.Type)
		}
		if _, e := test.block.answer(test.good); e != nil {
			t.Error(e)
		}
	}
	for _, item := range []map[string]any{{"choice": "x"}, {"intro": "injected"}, {"unknown": "x"}, {"agree": false}, {"name": strings.Repeat("字", 31)}} {
		raw := map[string]any{"name": "小林", "choice": "a", "agree": true}
		for k, v := range item {
			raw[k] = v
		}
		if _, err := d.answers(raw); err == nil {
			t.Error(item)
		}
	}
	d.Blocks = append(d.Blocks, d.Blocks[0])
	if err := d.validate(true); err == nil {
		t.Fatal("duplicate id")
	}
}

func formTestService(t *testing.T) *OpsService {
	t.Helper()
	dsn := os.Getenv("PERFORMANCE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set PERFORMANCE_TEST_DATABASE_URL for isolated schema integration test")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("forms_test_%d", time.Now().UnixNano())
	if _, err = conn.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		conn.Close(ctx)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := conn.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
		conn.Close(ctx)
	})
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	cfg.MaxConns = 6
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	migration, err := os.ReadFile("../../../../infra/migrations/159_universal_forms.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `CREATE TABLE admin_users(id bigint primary key);
 CREATE TABLE users(id bigint primary key);
 INSERT INTO admin_users VALUES(1);
 INSERT INTO users SELECT generate_series(1,30);
 CREATE TABLE announcements(form_id bigint, kind text);`+string(migration))
	if err != nil {
		t.Fatal(err)
	}
	return NewOpsService(pool, nil, "isolated-form-test")
}

func expectFormReason(t *testing.T, err error, reason string) {
	t.Helper()
	var problem *FormError
	if !errors.As(err, &problem) || problem.Reason != reason {
		t.Fatalf("expected %s, got %v", reason, err)
	}
}

func TestFormLifecycleDatabase(t *testing.T) {
	s := formTestService(t)
	ctx := context.Background()
	d := exampleForm()
	f, err := s.SaveForm(ctx, 0, 1, FormDraftInput{Draft: d})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.PublicForm(ctx, f.Code, 0); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("draft visible: %v", err)
	}
	f, err = s.FormAction(ctx, f.ID, 1, "publish", f.Revision)
	if err != nil {
		t.Fatal(err)
	}
	list, count, err := s.ListForms(ctx, "活动", "published", 10, 0)
	if err != nil || count != 1 || list[0].Draft != nil {
		t.Fatalf("list: %v %d", err, count)
	}
	input := FormSubmitInput{Version: f.Version, Answers: map[string]any{"name": "=A1", "choice": "a", "agree": true}, IdempotencyKey: "example-form-key", GuestID: "guest"}
	_, err = s.SubmitForm(ctx, f.Code, input, nil)
	expectFormReason(t, err, "login_required")
	type result struct {
		in      FormSubmitInput
		receipt *FormReceipt
		err     error
	}
	ch := make(chan result, 20)
	var wg sync.WaitGroup
	for i := 1; i <= 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			in := input
			in.IdempotencyKey = fmt.Sprintf("example-form-key-%d", i)
			in.UserID = int64(i)
			r, e := s.SubmitForm(ctx, f.Code, in, nil)
			ch <- result{in, r, e}
		}()
	}
	wg.Wait()
	close(ch)
	var accepted result
	successes := 0
	for r := range ch {
		if r.err == nil {
			successes++
			accepted = r
		} else {
			expectFormReason(t, r.err, "full")
		}
	}
	if successes != 1 {
		t.Fatalf("expected one success, got %d", successes)
	}
	view, err := s.PublicForm(ctx, f.Code, accepted.in.UserID)
	if err != nil || view.Receipt == nil || view.Availability != "full" || *view.Remaining != 0 {
		t.Fatalf("view: %+v %v", view, err)
	}
	replay, err := s.SubmitForm(ctx, f.Code, accepted.in, nil)
	if err != nil || replay.ReceiptNo != accepted.receipt.ReceiptNo {
		t.Fatalf("replay %v %v", replay, err)
	}
	other := accepted.in
	other.UserID = 29
	_, err = s.SubmitForm(ctx, f.Code, other, nil)
	expectFormReason(t, err, "idempotency_conflict")
	d.Blocks[2].Options[0].Label = "新方向"
	d.Title = "新标题"
	d.Rules.Capacity = 2
	f, err = s.SaveForm(ctx, f.ID, 1, FormDraftInput{Draft: d, Revision: f.Revision})
	if err != nil {
		t.Fatal(err)
	}
	if f.Published.Title == f.Title {
		t.Fatal("draft leaked")
	}
	_, err = s.FormAction(ctx, f.ID, 1, "publish", f.Revision-1)
	expectFormReason(t, err, "revision_conflict")
	f, err = s.FormAction(ctx, f.ID, 1, "publish", f.Revision)
	if err != nil {
		t.Fatal(err)
	}
	in := accepted.in
	in.IdempotencyKey = "example-form-key-unique"
	_, err = s.SubmitForm(ctx, f.Code, in, nil)
	expectFormReason(t, err, "version_changed")
	in.Version = f.Version
	_, err = s.SubmitForm(ctx, f.Code, in, nil)
	expectFormReason(t, err, "duplicate")
	filter := SubmissionFilter{FormID: f.ID, Limit: 20}
	page, err := s.FormSubmissions(ctx, filter)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 1 || page.Items[0].Answers["choice"] != "短片" || page.Items[0].Answers["name"] != "***" {
		t.Fatalf("%+v", page)
	}
	sid := page.Items[0].ID
	entry, err := s.GetFormSubmission(ctx, f.ID, sid, true)
	if err != nil || entry.Answers["name"] != "=A1" || entry.Design.Title != "活动报名" {
		t.Fatalf("entry %v %v", entry, err)
	}
	if _, err = s.GetFormSubmission(ctx, f.ID+1, sid, true); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal(err)
	}
	filter.Query = "=A1"
	masked, err := s.FormSubmissions(ctx, filter)
	if err != nil || masked.Total != 0 {
		t.Fatalf("search visible %v %v", masked, err)
	}
	filter.SearchAnswers = true
	var csv bytes.Buffer
	if err = s.ExportFormSubmissions(ctx, filter, &csv); err != nil || !strings.Contains(csv.String(), "'=A1") || !strings.Contains(csv.String(), "短片") {
		t.Fatalf("export: %v %s", err, csv.String())
	}
	if err = s.UpdateFormSubmission(ctx, f.ID, sid, 1, "completed", "已确认"); err != nil {
		t.Fatal(err)
	}
	if err = s.VoidFormSubmission(ctx, f.ID, sid, 1, "测试"); err != nil {
		t.Fatal(err)
	}
	if err = s.VoidFormSubmission(ctx, f.ID, sid, 1, "重复"); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatal(err)
	}
	if _, err = s.SubmitForm(ctx, f.Code, in, nil); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"pause", "resume", "archive", "copy"} {
		updated, err := s.FormAction(ctx, f.ID, 1, action, 0)
		if err != nil {
			t.Fatal(err)
		}
		if action == "copy" && (updated.Code == f.Code || updated.SubmissionCount != 0 || updated.Status != "draft") {
			t.Fatal("copy leaked")
		}
	}
}

func TestFormGuestDatabase(t *testing.T) {
	s := formTestService(t)
	ctx := context.Background()
	d := exampleForm()
	d.Rules = FormRules{Access: "public", UniqueBy: []string{"phone"}, RetentionDays: 1}
	d.Blocks = []FormBlock{{ID: "phone", Type: "phone", Label: "手机", Required: true}}
	f, err := s.SaveForm(ctx, 0, 1, FormDraftInput{Draft: d})
	if err != nil {
		t.Fatal(err)
	}
	f, err = s.FormAction(ctx, f.ID, 1, "publish", f.Revision)
	if err != nil {
		t.Fatal(err)
	}
	in := FormSubmitInput{GuestID: "guest", Version: 1, Answers: map[string]any{"phone": "139 1234-5678"}, IdempotencyKey: "guest-form-key"}
	_, err = s.SubmitForm(ctx, f.Code, in, nil)
	expectFormReason(t, err, "captcha_invalid")
	ok := func() bool { return true }
	if _, err = s.SubmitForm(ctx, f.Code, in, ok); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SubmitForm(ctx, f.Code, in, nil); err != nil {
		t.Fatal(err)
	}
	in.GuestID = "other"
	_, err = s.SubmitForm(ctx, f.Code, in, ok)
	expectFormReason(t, err, "idempotency_conflict")
	in.IdempotencyKey += "new"
	in.Answers["phone"] = "13912345678"
	_, err = s.SubmitForm(ctx, f.Code, in, ok)
	expectFormReason(t, err, "duplicate")
	if _, err = s.db.Exec(ctx, `UPDATE form_submissions SET expires_at=now()-interval '1 day'`); err != nil {
		t.Fatal(err)
	}
	n, err := s.PurgeExpiredFormData(ctx)
	if err != nil || n != 1 {
		t.Fatalf("purge: %d %v", n, err)
	}
	var scrubbed bool
	if err = s.db.QueryRow(ctx, `SELECT answers='{}' AND request_digest IS NULL AND user_id IS NULL AND NOT EXISTS (SELECT * FROM form_submission_keys) FROM form_submissions`).Scan(&scrubbed); err != nil || !scrubbed {
		t.Fatal("purge failed", err)
	}
}
