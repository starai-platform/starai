package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type AnnouncementError string

func (e AnnouncementError) Error() string { return string(e) }

type AnnouncementAction struct {
	Href        string `json:"href,omitempty"`
	ActionLabel string `json:"action_label,omitempty"`
	OpenMode    string `json:"open_mode,omitempty"`
	FormClosed  bool   `json:"form_closed,omitempty"`
}

type announcementFields struct {
	Title          string            `json:"title"`
	Content        string            `json:"content"`
	Level          string            `json:"level"`
	Kind           string            `json:"kind"`
	IsPublished    bool              `json:"is_published"`
	IsForced       bool              `json:"is_forced"`
	TargetType     string            `json:"target_type"`
	TargetURL      string            `json:"target_url,omitempty"`
	FormID         *int64            `json:"form_id,omitempty"`
	StartsAt       *time.Time        `json:"starts_at,omitempty"`
	EndsAt         *time.Time        `json:"ends_at,omitempty"`
	Placements     []string          `json:"placements"`
	Priority       int               `json:"priority"`
	DeliveryPaused bool              `json:"delivery_paused"`
	BannerStyle    map[string]string `json:"banner_style"`
	AnnouncementAction
}

type AnnouncementDTO struct {
	announcementFields
	ID               int64      `json:"id"`
	CreatedAt        time.Time  `json:"created_at"`
	LastPushedAt     *time.Time `json:"last_pushed_at,omitempty"`
	DeliveryRevision int64      `json:"delivery_revision"`
	FormTitle        string     `json:"form_title,omitempty"`
}

// Decode PATCH into the locked row so omitted fields survive status-only updates.
type AnnouncementInput map[string]json.RawMessage

var bannerColor = regexp.MustCompile("^#[a-fA-F0-9]{6}$")
var sourceName = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_-]{0,47}$")

func safeAnnouncementTarget(raw string) bool {
	if raw == "" || len(raw) > 2048 || strings.Contains(raw, "\\") || strings.IndexFunc(raw, unicode.IsSpace) >= 0 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Opaque != "" {
		return false
	}
	path := u.Path
	for i := 0; i < 3; i++ {
		if strings.HasPrefix(path, "//") || strings.Contains(path, "\\") || strings.IndexFunc(path, unicode.IsControl) >= 0 {
			return false
		}
		v, err := url.PathUnescape(path)
		if err != nil || v == path {
			break
		}
		path = v
	}
	if strings.HasPrefix(raw, "/") {
		return !u.IsAbs() && u.Host == "" && !strings.HasPrefix(raw, "//")
	}
	return u.Scheme == "https" && u.Hostname() != "" && strings.HasPrefix(raw, "https://")
}

func (in AnnouncementInput) apply(a *announcementFields) error {
	if len(in) == 0 {
		return AnnouncementError("请填写公告内容")
	}
	// A nested JSON object such as banner_style replaces the previous palette.
	if _, ok := in["banner_style"]; ok {
		a.BannerStyle = nil
	}
	data, err := json.Marshal(in)
	if err != nil || json.Unmarshal(data, a) != nil {
		return AnnouncementError("公告字段格式错误")
	}
	if _, ok := in["kind"]; !ok && a.Kind != "banner" {
		if a.IsForced {
			a.Kind = "forced"
		} else {
			a.Kind = "normal"
		}
	}
	a.IsForced = a.Kind == "forced"
	a.Title = strings.TrimSpace(a.Title)
	a.Content = strings.TrimSpace(a.Content)
	a.ActionLabel = strings.TrimSpace(a.ActionLabel)
	a.TargetURL = strings.TrimSpace(a.TargetURL)
	if !slices.Contains([]string{"normal", "forced", "banner"}, a.Kind) || !slices.Contains([]string{"info", "success", "warning"}, a.Level) {
		return AnnouncementError("无效的公告类型或级别")
	}
	if a.Title == "" || utf8.RuneCountInString(a.Title) > 256 || (a.Kind != "banner" && a.Content == "") || len(a.Content) > 100000 || utf8.RuneCountInString(a.ActionLabel) > 32 {
		return AnnouncementError("请检查公告标题、正文或按钮文案长度")
	}
	if !slices.Contains([]string{"auto", "same", "new"}, a.OpenMode) {
		return AnnouncementError("无效的打开方式")
	}
	switch a.TargetType {
	case "url":
		if !safeAnnouncementTarget(a.TargetURL) {
			return AnnouncementError("仅允许以 / 开头的站内路径或有效的 HTTPS 地址")
		}
		a.FormID = nil
	case "form":
		if a.FormID == nil || *a.FormID < 1 {
			return AnnouncementError("请选择关联表单")
		}
		a.TargetURL = ""
	case "none":
		a.TargetURL = ""
		a.FormID = nil
		a.ActionLabel = ""
	default:
		return AnnouncementError("无效的跳转目标")
	}
	if a.Kind != "banner" {
		a.DeliveryPaused = false
		if _, ok := in["kind"]; ok {
			a.StartsAt = nil
			a.EndsAt = nil
		}
	}
	if a.EndsAt != nil && a.StartsAt != nil && !a.EndsAt.After(*a.StartsAt) {
		return AnnouncementError("结束时间必须晚于开始时间")
	}
	if len(a.Placements) < 1 || len(a.Placements) > 2 || a.Priority < 0 || a.Priority > 9999 {
		return AnnouncementError("请选择投放位置并设置 0–9999 优先级")
	}
	for _, p := range a.Placements {
		if p != "home" && p != "workbench" {
			return AnnouncementError("未知的投放位置")
		}
	}
	if a.BannerStyle == nil {
		a.BannerStyle = map[string]string{}
	}
	for k, v := range a.BannerStyle {
		if !slices.Contains([]string{"accent", "start", "end", "text", "button", "button_text"}, k) || !bannerColor.MatchString(v) {
			return AnnouncementError("颜色格式应为 #RRGGBB")
		}
	}
	return nil
}

func (s *OpsService) signedFormSource(code, source string) string {
	mac := hmac.New(sha256.New, []byte(s.cipherKey))
	fmt.Fprintf(mac, "form-source:v1:%s:%s", code, source)
	return source + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// Custom channel links do not grant access. They only attribute submitted forms.
func (s *OpsService) FormChannelSource(ctx context.Context, id int64, name string) (string, error) {
	if !sourceName.MatchString(name) || slices.Contains([]string{"banner", "announcement", "notification", "direct", "admin"}, strings.ToLower(name)) {
		return "", formInvalid("渠道码须由 1–48 位字母、数字、短横线或下划线组成，以字母或数字开头，不可使用系统渠道名")
	}
	var code string
	var version int
	err := s.db.QueryRow(ctx, "SELECT code,version FROM forms WHERE id=$1 AND version>0 AND status<>'archived'", id).Scan(&code, &version)
	if err != nil {
		return "", err
	}
	return s.signedFormSource(code, fmt.Sprintf("%s.custom.%d", name, version)), nil
}

func (s *OpsService) VerifyFormSource(code, source string) string {
	parts := strings.Split(source, ".")
	if len(parts) != 4 || !sourceName.MatchString(parts[0]) || len(source) > 180 {
		return "direct"
	}
	if hmac.Equal([]byte(s.signedFormSource(code, strings.Join(parts[:3], "."))), []byte(source)) {
		return parts[0]
	}
	return "direct"
}

func (s *OpsService) resolveAnnouncement(a *AnnouncementDTO, code, channel string) {
	a.Href = ""
	if a.TargetType == "url" && safeAnnouncementTarget(a.TargetURL) {
		a.Href = a.TargetURL
	}
	if a.TargetType == "form" && code != "" {
		src := fmt.Sprintf("%s.%d.%d", channel, a.ID, a.DeliveryRevision)
		a.Href = "/f/" + url.PathEscape(code) + "?source=" + s.signedFormSource(code, src)
	}
}

// Closed registration changes the action, never the advertising schedule.
const announcementJoin = ` LEFT JOIN forms f ON f.id=a.form_id `
const formClosedSQL = `coalesce(f.status<>'published' OR f.starts_at>now() OR f.ends_at<=now() OR
 (f.capacity>0 AND f.submission_count>=f.capacity),false)`
const announcementCols = `to_jsonb(a),coalesce(f.code,''),coalesce(f.published->>'title',f.title,''),` + formClosedSQL
const activeAnnouncement = `a.is_published AND NOT a.delivery_paused AND (a.starts_at IS NULL OR a.starts_at<=now()) AND (a.ends_at IS NULL OR a.ends_at>now())`

func (s *OpsService) announcements(ctx context.Context, suffix, channel string, args ...any) ([]AnnouncementDTO, error) {
	rows, err := s.db.Query(ctx, "SELECT "+announcementCols+" FROM announcements a"+announcementJoin+suffix, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []AnnouncementDTO{}
	for rows.Next() {
		var a AnnouncementDTO
		var code string
		if err := rows.Scan(&a, &code, &a.FormTitle, &a.FormClosed); err != nil {
			return nil, err
		}
		s.resolveAnnouncement(&a, code, channel)
		if channel != "admin" {
			a.LastPushedAt = nil
			a.FormTitle = ""
			a.FormID = nil
			a.TargetURL = ""
		}
		items = append(items, a)
	}
	return items, rows.Err()
}
func (s *OpsService) ListActiveAnnouncements(ctx context.Context) ([]AnnouncementDTO, error) {
	return s.announcements(ctx, "WHERE "+activeAnnouncement+" AND a.kind<>'banner' ORDER BY a.created_at DESC LIMIT 20", "announcement")
}
func (s *OpsService) ListBanners(ctx context.Context, placement string) ([]AnnouncementDTO, error) {
	return s.announcements(ctx, "WHERE "+activeAnnouncement+" AND a.kind='banner' AND $1=ANY(a.placements) ORDER BY a.priority DESC,a.published_at DESC,a.id DESC", "banner", placement)
}
func (s *OpsService) ListAllAnnouncements(ctx context.Context) ([]AnnouncementDTO, error) {
	return s.announcements(ctx, "ORDER BY a.created_at DESC,a.id DESC", "admin")
}

func (s *OpsService) CreateAnnouncement(ctx context.Context, adminID int64, in AnnouncementInput) (int64, error) {
	return s.saveAnnouncement(ctx, 0, adminID, in)
}
func (s *OpsService) UpdateAnnouncement(ctx context.Context, id int64, in AnnouncementInput) error {
	if id <= 0 {
		return AnnouncementError("无效的公告编号")
	}
	_, err := s.saveAnnouncement(ctx, id, 0, in)
	return err
}
func (s *OpsService) saveAnnouncement(ctx context.Context, id, adminID int64, in AnnouncementInput) (int64, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	a := announcementFields{Kind: "normal", Level: "info", TargetType: "none", AnnouncementAction: AnnouncementAction{OpenMode: "auto"}, Placements: []string{"home", "workbench"}}
	if id != 0 {
		err = tx.QueryRow(ctx, "SELECT to_jsonb(a) FROM announcements a WHERE id=$1 FOR UPDATE", id).Scan(&a)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, AnnouncementError("公告不存在")
		}
		if err != nil {
			return 0, err
		}
	}
	old := a
	// JSON decoding updates a non-nil pointer in place. Retain the old ID
	// independently so re-targeting invalidates previously sent links.
	if a.FormID != nil {
		oldID := *a.FormID
		old.FormID = &oldID
	}
	if err := in.apply(&a); err != nil {
		return 0, err
	}
	changed := old.TargetType != a.TargetType || old.TargetURL != a.TargetURL || old.Kind != a.Kind ||
		(old.FormID != nil && a.FormID != nil && *old.FormID != *a.FormID)
	if a.FormID != nil && (changed || a.IsPublished && !old.IsPublished) {
		var published bool
		if err = tx.QueryRow(ctx, "SELECT version>0 AND status<>'archived' FROM forms WHERE id=$1 FOR SHARE", *a.FormID).Scan(&published); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return 0, err
		}
		if !published {
			return 0, AnnouncementError("请选择已发布、未归档的表单")
		}
	}
	args := []any{a.Title, a.Content, a.Level, a.IsPublished, a.IsForced, a.Kind, a.TargetType, a.TargetURL, a.FormID, a.ActionLabel, a.OpenMode, a.StartsAt, a.EndsAt, a.Placements, a.Priority, a.BannerStyle, a.DeliveryPaused}
	if id == 0 {
		err = tx.QueryRow(ctx, `INSERT INTO announcements
   (title,content,level,is_published,is_forced,kind,target_type,target_url,form_id,action_label,open_mode,starts_at,ends_at,placements,priority,banner_style,delivery_paused,created_by,published_at)
   VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,CASE WHEN $4 THEN now() END) RETURNING id`, append(args, adminID)...).Scan(&id)
	} else {
		_, err = tx.Exec(ctx, `UPDATE announcements SET title=$1,content=$2,level=$3,is_published=$4,is_forced=$5,kind=$6,target_type=$7,target_url=$8,form_id=$9,action_label=$10,open_mode=$11,starts_at=$12,ends_at=$13,placements=$14,priority=$15,banner_style=$16,delivery_paused=$17,
    published_at=CASE WHEN $4 AND NOT is_published THEN now() ELSE published_at END,
    delivery_revision=delivery_revision+CASE WHEN $19 THEN 1 ELSE 0 END,updated_at=now() WHERE id=$18`, append(args, id, changed)...)
	}
	if err != nil {
		return 0, err
	}
	if a.IsPublished && !old.IsPublished && a.Kind != "banner" {
		if err = broadcastAnnouncement(ctx, tx, id, false); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit(ctx)
}

func broadcastAnnouncement(ctx context.Context, tx pgx.Tx, id int64, manual bool) error {
	var revision int64
	err := tx.QueryRow(ctx, `UPDATE announcements a SET last_pushed_at=now() WHERE id=$1 AND `+activeAnnouncement+` RETURNING delivery_revision`, id).Scan(&revision)
	if errors.Is(err, pgx.ErrNoRows) {
		if manual {
			return AnnouncementError("仅可推送正在展示的公告")
		}
		return nil
	}
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO notifications (user_id,title,content,type,announcement_id,delivery_revision)
 SELECT u.id,a.title,a.content,'announcement',a.id,$2 FROM users u CROSS JOIN announcements a WHERE u.status='active' AND a.id=$1`, id, revision)
	return err
}
func (s *OpsService) PushAnnouncementNotifications(ctx context.Context, id int64) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = broadcastAnnouncement(ctx, tx, id, true); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
func (s *OpsService) DeleteAnnouncement(ctx context.Context, id int64) error {
	_, err := s.db.Exec(ctx, "DELETE FROM announcements WHERE id=$1", id)
	return err
}

type NotificationDTO struct {
	WorkPublicID string `json:"work_public_id,omitempty"`
	ID           int64  `json:"id"`
	Title        string `json:"title"`
	Content      string `json:"content"`
	Type         string `json:"type"`
	IsRead       bool   `json:"is_read"`
	CreatedAt    string `json:"created_at"`
	AnnouncementAction
}

func (s *OpsService) ListNotifications(ctx context.Context, userID int64) ([]NotificationDTO, int, error) {
	rows, err := s.db.Query(ctx, `SELECT n.id,n.title,n.content,n.type,n.is_read,n.created_at,n.work_public_id,
  coalesce(a.id,0),coalesce(a.delivery_revision,0),coalesce(a.target_type,''),coalesce(a.target_url,''),coalesce(a.action_label,''),coalesce(a.open_mode,''),coalesce(f.code,''),`+formClosedSQL+`
  FROM notifications n LEFT JOIN announcements a ON a.id=n.announcement_id AND a.delivery_revision=n.delivery_revision AND `+activeAnnouncement+announcementJoin+` WHERE n.user_id=$1 ORDER BY n.created_at DESC,n.id DESC LIMIT 50`, userID)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := []NotificationDTO{}
	for rows.Next() {
		var n NotificationDTO
		var a AnnouncementDTO
		var created time.Time
		var code string
		var workID *string
		if err := rows.Scan(&n.ID, &n.Title, &n.Content, &n.Type, &n.IsRead, &created, &workID, &a.ID, &a.DeliveryRevision, &a.TargetType, &a.TargetURL, &a.ActionLabel, &a.OpenMode, &code, &a.FormClosed); err != nil {
			return nil, 0, err
		}
		if workID != nil {
			n.WorkPublicID = notificationWorkID(*workID)
		}
		s.resolveAnnouncement(&a, code, "notification")
		n.AnnouncementAction = a.AnnouncementAction
		n.CreatedAt = created.Format(time.RFC3339)
		items = append(items, n)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var unread int
	err = s.db.QueryRow(ctx, "SELECT COUNT(*) FROM notifications WHERE user_id=$1 AND is_read=false", userID).Scan(&unread)
	return items, unread, err
}
