package service

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
)

func announcementPatch(t *testing.T, data string) AnnouncementInput {
	t.Helper()
	var in AnnouncementInput
	if err := json.Unmarshal([]byte(data), &in); err != nil {
		t.Fatal(err)
	}
	return in
}

func TestAnnouncementValidation(t *testing.T) {
	for _, raw := range []string{"//outside.invalid", "/%2foutside.invalid", "/%255cother", "javascript:alert(1)", "http://external.invalid", "https://user@external.invalid", "/\\example.invalid", "/%0D"} {
		if safeAnnouncementTarget(raw) {
			t.Errorf("unsafe target: %s", raw)
		}
	}
	for _, raw := range []string{"/app", "/f/abc?source=test", "https://example.org/event#faq"} {
		if !safeAnnouncementTarget(raw) {
			t.Errorf("valid target rejected: %s", raw)
		}
	}
	a := announcementFields{Title: "标题", Content: "内容", Level: "info", Kind: "normal", TargetType: "none", Placements: []string{"home"}, AnnouncementAction: AnnouncementAction{OpenMode: "auto"}}
	if err := announcementPatch(t, `{"is_forced":true}`).apply(&a); err != nil || !a.IsForced || a.Kind != "forced" {
		t.Fatal("legacy flag", err)
	}
	if err := announcementPatch(t, `{"kind":"banner","is_forced":true,"banner_style":{"accent":"#12D6A3"}}`).apply(&a); err != nil || a.IsForced {
		t.Fatal("type conflict", err)
	}
	if err := announcementPatch(t, `{"banner_style":{"accent":"red"}}`).apply(&a); err == nil {
		t.Fatal("unsafe palette")
	}
}

func TestAnnouncementDeliveryDatabase(t *testing.T) {
	s := formTestService(t)
	ctx := context.Background()
	mig := func(name string) string {
		b, err := os.ReadFile("../../../../infra/migrations/" + name + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	ops := strings.Split(mig("004_ops.up"), "CREATE TABLE daily_checkins")[0]
	_, err := s.db.Exec(ctx, `DROP TABLE announcements;
  ALTER TABLE users ADD COLUMN status text DEFAULT 'active';`+ops+mig("025_forced_announcements.up")+mig("151_notification_work_public_id.up")+`
  INSERT INTO announcements(title,content,is_forced) VALUES ('旧公告','正文',true);`+mig("160_announcement_banners.up"))
	if err != nil {
		t.Fatal(err)
	}
	notices, err := s.ListActiveAnnouncements(ctx)
	if err != nil || len(notices) != 1 || notices[0].Kind != "forced" {
		t.Fatal("legacy", notices, err)
	}
	f, err := s.SaveForm(ctx, 0, 1, FormDraftInput{Draft: exampleForm()})
	if err != nil {
		t.Fatal(err)
	}
	f, err = s.FormAction(ctx, f.ID, 1, "publish", f.Revision)
	if err != nil {
		t.Fatal(err)
	}
	id, err := s.CreateAnnouncement(ctx, 1, announcementPatch(t, fmt.Sprintf(`{"title":"报名","kind":"banner","target_type":"form","form_id":%d,"placements":["home"],"banner_style":{"accent":"#111111"},"is_published":true}`, f.ID)))
	if err != nil {
		t.Fatal(err)
	}
	patch := func(raw string) {
		t.Helper()
		if e := s.UpdateAnnouncement(ctx, id, announcementPatch(t, raw)); e != nil {
			t.Fatal(e)
		}
	}
	check := func(count int) []AnnouncementDTO {
		t.Helper()
		a, e := s.ListBanners(ctx, "home")
		if e != nil || len(a) != count {
			t.Fatalf("banners: %+v %v", a, e)
		}
		return a
	}
	a := check(1)[0]
	custom, err := s.FormChannelSource(ctx, f.ID, "wechat_1")
	if err != nil || s.VerifyFormSource(f.Code, custom) != "wechat_1" || s.VerifyFormSource(f.Code, "wechat_1") != "direct" {
		t.Fatal("channel", err)
	}
	if _, err = s.FormChannelSource(ctx, f.ID, "banner"); err == nil {
		t.Fatal("reserved channel")
	}
	target, err := url.Parse(a.Href)
	if err != nil || target.Path != "/f/"+f.Code || s.VerifyFormSource(f.Code, target.Query().Get("source")) != "banner" || s.VerifyFormSource("other", target.Query().Get("source")) != "direct" {
		t.Fatal(a, err)
	}
	if b, e := s.ListBanners(ctx, "workbench"); len(b) != 0 || e != nil {
		t.Fatal("placements", e)
	}
	if n, e := s.ListActiveAnnouncements(ctx); len(n) != 1 || e != nil {
		t.Fatal("leaked into notices", e)
	}
	patch(`{"delivery_paused":true}`)
	check(0)
	if err = s.PushAnnouncementNotifications(ctx, id); err == nil {
		t.Fatal("paused push")
	}
	patch(`{"delivery_paused":false}`)
	check(1)
	patch(`{"is_published":false}`)
	check(0)
	patch(`{"is_published":true}`)
	if check(1)[0].BannerStyle["accent"] != "#111111" {
		t.Fatal("lost style")
	}
	if _, e := s.FormAction(ctx, f.ID, 1, "pause", 0); e != nil {
		t.Fatal(e)
	}
	if !check(1)[0].FormClosed {
		t.Fatal("expected unavailable but still displayed")
	}
	if _, count, e := s.ListNotifications(ctx, 1); e != nil || count != 0 {
		t.Fatal("automatic banner notification", count, e)
	}
	if err = s.PushAnnouncementNotifications(ctx, id); err != nil {
		t.Fatal(err)
	}
	if n, count, e := s.ListNotifications(ctx, 1); e != nil || count != 1 || !strings.HasPrefix(n[0].Href, "/f/") {
		t.Fatal(n, e)
	}
	other, err := s.SaveForm(ctx, 0, 1, FormDraftInput{Draft: exampleForm()})
	if err != nil {
		t.Fatal(err)
	}
	retarget := announcementPatch(t, fmt.Sprintf(`{"form_id":%d}`, other.ID))
	if err = s.UpdateAnnouncement(ctx, id, retarget); err == nil {
		t.Fatal("retargeted to draft")
	}
	if _, err = s.FormAction(ctx, other.ID, 1, "publish", other.Revision); err != nil {
		t.Fatal(err)
	}
	if err = s.UpdateAnnouncement(ctx, id, retarget); err != nil {
		t.Fatal(err)
	}
	if n, _, e := s.ListNotifications(ctx, 1); e != nil || n[0].Href != "" {
		t.Fatal("old notification silently retargeted to new form", e)
	}
	patch(`{"target_type":"url","target_url":"https://example.org"}`)
	if n, _, e := s.ListNotifications(ctx, 1); e != nil || n[0].Href != "" {
		t.Fatal("stale notification link", e)
	}
	patch(`{"ends_at":"2020-01-01T00:00:00Z"}`)
	check(0)
	patch(`{"ends_at":null}`)
	check(1)
	_, err = s.CreateAnnouncement(ctx, 1, announcementPatch(t, `{"title":"普通","content":"正文","is_published":true,"target_type":"url","target_url":"/app"}`))
	if err != nil {
		t.Fatal(err)
	}
	if n, count, e := s.ListNotifications(ctx, 1); e != nil || count != 2 || n[0].Href != "/app" {
		t.Fatal(n, e)
	}
	if _, err = s.db.Exec(ctx, `INSERT INTO notifications(user_id,title,content,type,work_public_id) VALUES (1,'work','completed','task',' work_12 ')`); err != nil {
		t.Fatal(err)
	}
	if n, count, e := s.ListNotifications(ctx, 1); e != nil || count != 3 || n[0].WorkPublicID != "work_12" || n[0].Href != "" || n[1].Href != "/app" || n[1].WorkPublicID != "" {
		t.Fatal("work and announcement notification targets must coexist", n, e)
	}
	if _, err = s.db.Exec(ctx, mig("160_announcement_banners.down")); err != nil {
		t.Fatal(err)
	}
}
