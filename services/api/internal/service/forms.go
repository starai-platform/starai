package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

type UniversalForm struct {
	ID              int64       `json:"id"`
	Code            string      `json:"code"`
	Title           string      `json:"title"`
	Status          string      `json:"status"`
	Availability    string      `json:"availability"`
	Revision        int         `json:"revision"`
	Version         int         `json:"version"`
	Capacity        int         `json:"capacity"`
	SubmissionCount int         `json:"submission_count"`
	StartsAt        *time.Time  `json:"starts_at,omitempty"`
	EndsAt          *time.Time  `json:"ends_at,omitempty"`
	CreatedAt       time.Time   `json:"created_at"`
	UpdatedAt       time.Time   `json:"updated_at"`
	BannerCount     int         `json:"banner_count"`
	Draft           *FormDesign `json:"draft,omitempty"`
	Published       *FormDesign `json:"published,omitempty"`
}

type FormDraftInput struct {
	Revision int        `json:"revision"`
	Draft    FormDesign `json:"draft"`
}

func (f UniversalForm) availability(now time.Time) string {
	switch {
	case f.Status != "published":
		return f.Status
	case f.StartsAt != nil && now.Before(*f.StartsAt):
		return "upcoming"
	case f.EndsAt != nil && !now.Before(*f.EndsAt):
		return "ended"
	case f.Capacity > 0 && f.SubmissionCount >= f.Capacity:
		return "full"
	default:
		return "open"
	}
}

const formColumns = `f.id,f.code,f.title,f.status,f.revision,f.version,f.capacity,f.submission_count,
f.starts_at,f.ends_at,f.created_at,f.updated_at`
const bannerCount = `(SELECT count(*) FROM announcements a WHERE a.form_id=f.id AND a.kind='banner')`

func scanForm(row pgx.Row, detail bool) (*UniversalForm, error) {
	f := &UniversalForm{}
	dest := []any{&f.ID, &f.Code, &f.Title, &f.Status, &f.Revision, &f.Version, &f.Capacity, &f.SubmissionCount,
		&f.StartsAt, &f.EndsAt, &f.CreatedAt, &f.UpdatedAt, &f.BannerCount}
	if detail {
		dest = append(dest, &f.Draft, &f.Published)
	}
	if err := row.Scan(dest...); err != nil {
		return nil, err
	}
	f.Availability = f.availability(time.Now())
	return f, nil
}

func (s *OpsService) ListForms(ctx context.Context, q, status string, limit, offset int) ([]*UniversalForm, int, error) {
	const filter = ` FROM forms f WHERE ($1='' OR f.title ILIKE '%'||$1||'%' OR f.code=$1) AND ($2='' OR f.status=$2)`
	var total int
	if err := s.db.QueryRow(ctx, `SELECT count(*)`+filter, q, status).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+formColumns+","+bannerCount+filter+` ORDER BY f.updated_at DESC,f.id DESC LIMIT $3 OFFSET $4`, q, status, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	result := []*UniversalForm{}
	for rows.Next() {
		f, err := scanForm(rows, false)
		if err != nil {
			return nil, 0, err
		}
		result = append(result, f)
	}
	return result, total, rows.Err()
}

type formQuerier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func adminForm(ctx context.Context, db formQuerier, id int64, lock bool) (*UniversalForm, error) {
	q := `SELECT ` + formColumns + "," + bannerCount + `,draft,published FROM forms f WHERE id=$1`
	if lock {
		q += " FOR UPDATE OF f"
	}
	return scanForm(db.QueryRow(ctx, q, id), true)
}
func (s *OpsService) AdminForm(ctx context.Context, id int64) (*UniversalForm, error) {
	return adminForm(ctx, s.db, id, false)
}

func newFormCode() string {
	buf := make([]byte, 12)
	rand.Read(buf)
	return base64.RawURLEncoding.EncodeToString(buf)
}

func insertForm(ctx context.Context, tx pgx.Tx, admin int64, d FormDesign) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `INSERT INTO forms(code,title,draft,created_by,updated_by) VALUES($1,$2,$3,$4,$4) RETURNING id`, newFormCode(), d.Title, d, admin).Scan(&id)
	return id, err
}

// Draft edits never overwrite the public design or its runtime rules.
func (s *OpsService) SaveForm(ctx context.Context, id, admin int64, in FormDraftInput) (*UniversalForm, error) {
	if err := in.Draft.validate(false); err != nil {
		return nil, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if id == 0 {
		id, err = insertForm(ctx, tx, admin, in.Draft)
	} else {
		tag, e := tx.Exec(ctx, `UPDATE forms SET title=$3,draft=$4,revision=revision+1,updated_by=$5,updated_at=now()
 WHERE id=$1 AND revision=$2 AND status<>'archived'`, id, in.Revision, in.Draft.Title, in.Draft, admin)
		if e != nil {
			return nil, e
		}
		if tag.RowsAffected() == 0 {
			return nil, formConflict("revision_conflict", "表单已更新或归档，请刷新后再试")
		}
	}
	if err != nil {
		return nil, err
	}
	f, err := adminForm(ctx, tx, id, false)
	if err != nil {
		return nil, err
	}
	return f, tx.Commit(ctx)
}

func checkFormPublish(ctx context.Context, tx pgx.Tx, f *UniversalForm) error {
	d := f.Draft
	if err := d.validate(true); err != nil {
		return err
	}
	if d.Rules.Capacity != 0 && d.Rules.Capacity < f.SubmissionCount {
		return formInvalid("名额不能低于当前有效报名人数")
	}
	if f.Published == nil {
		return nil
	}
	var hasData bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM form_submissions WHERE form_id=$1)`, f.ID).Scan(&hasData); err != nil {
		return err
	}
	if !hasData {
		return nil
	}
	prev, cur := f.Published.Rules, d.Rules
	if prev.Access != cur.Access || len(prev.UniqueBy) != len(cur.UniqueBy) {
		return formInvalid("已有报名记录，修改报名方式或去重规则需复制表单")
	}
	for _, id := range prev.UniqueBy {
		if !slices.Contains(cur.UniqueBy, id) {
			return formInvalid("已有报名记录，不能修改去重字段")
		}
		if id == "user_id" {
			continue
		}
		for _, old := range f.Published.Blocks {
			if old.ID == id && !slices.ContainsFunc(d.Blocks, func(b FormBlock) bool { return b.ID == id && b.Type == old.Type }) {
				return formInvalid("已有报名记录，不能修改去重字段类型")
			}
		}
	}
	return nil
}

func (s *OpsService) FormAction(ctx context.Context, id, admin int64, action string, revision int) (*UniversalForm, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	f, err := adminForm(ctx, tx, id, true)
	if err != nil {
		return nil, err
	}
	if f.Status == "archived" && action != "copy" {
		return nil, formConflict("archived", "该表单已归档")
	}
	switch action {
	case "copy":
		d := *f.Draft
		d.Title = string([]rune(d.Title)[:min(155, len([]rune(d.Title)))]) + "（副本）"
		d.Rules.StartsAt, d.Rules.EndsAt = "", ""
		id, err = insertForm(ctx, tx, admin, d)
	case "publish":
		if revision != f.Revision {
			return nil, formConflict("revision_conflict", "表单已更新，请刷新后重新发布")
		}
		if err := checkFormPublish(ctx, tx, f); err != nil {
			return nil, err
		}
		rule := f.Draft.Rules
		start, _ := formDate(rule.StartsAt)
		end, _ := formDate(rule.EndsAt)
		if _, err = tx.Exec(ctx, `INSERT INTO form_versions(form_id,version,design,published_by) VALUES($1,$2,$3,$4)`, id, f.Version+1, f.Draft, admin); err != nil {
			return nil, err
		}
		_, err = tx.Exec(ctx, `UPDATE forms SET published=draft,status='published',version=version+1,revision=revision+1,
  updated_by=$2,updated_at=now(),capacity=$3,starts_at=$4,ends_at=$5 WHERE id=$1`, id, admin, rule.Capacity, start, end)
	case "pause", "resume", "archive":
		if action == "pause" && f.Status != "published" || action == "resume" && f.Status != "paused" {
			return nil, formConflict("invalid_status", "当前状态不支持该操作")
		}
		status := map[string]string{"pause": "paused", "resume": "published", "archive": "archived"}[action]
		_, err = tx.Exec(ctx, `UPDATE forms SET status=$2,revision=revision+1,updated_by=$3,updated_at=now() WHERE id=$1`, id, status, admin)
	default:
		return nil, formInvalid("操作无效")
	}
	if err != nil {
		return nil, err
	}
	result, err := adminForm(ctx, tx, id, false)
	if err != nil {
		return nil, err
	}
	return result, tx.Commit(ctx)
}

func publicForm(ctx context.Context, db formQuerier, code string, lock bool) (*UniversalForm, error) {
	q := `SELECT ` + formColumns + `,0,NULL,published FROM forms f WHERE code=$1 AND version>0`
	if lock {
		q += " FOR UPDATE OF f"
	}
	return scanForm(db.QueryRow(ctx, q, code), true)
}

type PublicForm struct {
	Code         string       `json:"code"`
	Availability string       `json:"availability"`
	Version      int          `json:"version"`
	Design       *FormDesign  `json:"design"`
	LoggedIn     bool         `json:"logged_in"`
	Receipt      *FormReceipt `json:"receipt,omitempty"`
	Remaining    *int         `json:"remaining,omitempty"`
}
type FormReceipt struct {
	ReceiptNo string    `json:"receipt_no"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *OpsService) PublicForm(ctx context.Context, code string, userID int64) (*PublicForm, error) {
	f, err := publicForm(ctx, s.db, code, false)
	if err != nil {
		return nil, err
	}
	result := &PublicForm{Code: code, Availability: f.Availability, Version: f.Version, Design: f.Published, LoggedIn: userID > 0}
	if f.Status == "archived" {
		result.Design = &FormDesign{Title: f.Published.Title, SchemaVersion: 1, Blocks: []FormBlock{}, Rules: FormRules{Access: "login", UniqueBy: []string{}}}
		return result, nil
	}
	if f.Published.Rules.ShowRemaining && f.Capacity > 0 {
		remaining := f.Capacity - f.SubmissionCount
		result.Remaining = &remaining
	}
	if userID > 0 && slices.Contains(f.Published.Rules.UniqueBy, "user_id") {
		var receipt FormReceipt
		err = s.db.QueryRow(ctx, `SELECT receipt_no,created_at FROM form_submissions WHERE form_id=$1 AND user_id=$2 AND status<>'void'
  AND (expires_at IS NULL OR expires_at>now()) ORDER BY created_at DESC LIMIT 1`, f.ID, userID).Scan(&receipt.ReceiptNo, &receipt.CreatedAt)
		if err == nil {
			result.Receipt = &receipt
		} else if err != pgx.ErrNoRows {
			return nil, err
		}
	}
	return result, nil
}
