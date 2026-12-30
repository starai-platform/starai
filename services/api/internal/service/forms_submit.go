package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type FormSubmitInput struct {
	Version        int            `json:"version"`
	Answers        map[string]any `json:"answers"`
	Source         string         `json:"source"`
	CaptchaID      string         `json:"captcha_id"`
	CaptchaCode    string         `json:"captcha_code"`
	IdempotencyKey string         `json:"-"`
	GuestID        string         `json:"-"`
	UserID         int64          `json:"-"`
}

func (s *OpsService) formDigest(parts ...any) []byte {
	h := hmac.New(sha256.New, []byte(s.cipherKey))
	_ = json.NewEncoder(h).Encode(parts)
	return h.Sum(nil)
}

func formKeys(s *OpsService, f *UniversalForm, answers map[string]any, userID int64) map[string][]byte {
	keys := map[string][]byte{}
	for _, id := range f.Published.Rules.UniqueBy {
		value := strconv.FormatInt(userID, 10)
		if id != "user_id" {
			value = strings.ToLower(strings.TrimSpace(fmt.Sprint(answers[id])))
			for _, b := range f.Published.Blocks {
				if b.ID == id && b.Type == "phone" {
					value = normalizeFormPhone(value)
				}
			}
		}
		keys[id] = s.formDigest("form-unique", f.ID, id, value)
	}
	return keys
}

// The form row serializes submissions, releases and publication. Replays return
// their original receipt before any one-time challenge or availability checks.
func (s *OpsService) SubmitForm(ctx context.Context, code string, in FormSubmitInput, verifyCaptcha func() bool) (*FormReceipt, error) {
	if len(in.IdempotencyKey) < 12 || !formIDPattern.MatchString(in.IdempotencyKey) {
		return nil, formInvalid("请提供有效的提交标识")
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	f, err := publicForm(ctx, tx, code, true)
	if err != nil {
		return nil, err
	}
	d := f.Published
	if d.Rules.Access == "login" && in.UserID == 0 {
		return nil, &FormError{Status: 401, Message: "请先登录后报名", Reason: "login_required"}
	}
	if in.UserID == 0 && in.GuestID == "" {
		return nil, formInvalid("访客会话失效，请刷新页面")
	}
	if in.UserID > 0 {
		in.GuestID = ""
	}
	digest := s.formDigest("form-submit", f.ID, in.UserID, in.GuestID, in.Version, in.Answers)
	var receipt FormReceipt
	var prior []byte
	var oldStatus string
	err = tx.QueryRow(ctx, `SELECT request_digest,receipt_no,created_at,status FROM form_submissions WHERE form_id=$1 AND idempotency_key=$2
 AND (expires_at IS NULL OR expires_at>now())`, f.ID, in.IdempotencyKey).Scan(&prior, &receipt.ReceiptNo, &receipt.CreatedAt, &oldStatus)
	if err == nil {
		if !hmac.Equal(prior, digest) || oldStatus == "void" {
			return nil, formConflict("idempotency_conflict", "提交标识已被使用，请刷新后重试")
		}
		return &receipt, nil
	}
	if err != pgx.ErrNoRows {
		return nil, err
	}
	if f.Availability != "open" {
		msg := map[string]string{"full": "报名名额已满", "paused": "报名已暂停", "archived": "活动已结束", "upcoming": "报名尚未开始", "ended": "报名已截止"}
		return nil, formConflict(f.Availability, msg[f.Availability])
	}
	if f.Version != in.Version {
		return nil, formConflict("version_changed", "表单内容已更新，请重新确认")
	}
	answers, err := d.answers(in.Answers)
	if err != nil {
		return nil, err
	}
	if in.UserID == 0 && (d.Rules.Captcha == nil || *d.Rules.Captcha) && (verifyCaptcha == nil || !verifyCaptcha()) {
		return nil, &FormError{Status: 400, Reason: "captcha_invalid", Message: "验证码错误或已失效"}
	}
	now := time.Now()
	if f.EndsAt != nil && !now.Before(*f.EndsAt) {
		return nil, formConflict("ended", "报名已截止")
	}
	var expires *time.Time
	if d.Rules.RetentionDays > 0 {
		exp := now.AddDate(0, 0, d.Rules.RetentionDays)
		expires = &exp
	}
	var sid int64
	receipt.ReceiptNo = "SA-" + newFormCode()
	err = tx.QueryRow(ctx, `INSERT INTO form_submissions(form_id,version,receipt_no,user_id,answers,idempotency_key,request_digest,source,expires_at,created_at,updated_at)
 VALUES($1,$2,$3,NULLIF($4::bigint,0),$5,$6,$7,$8,$9,$10,$10) ON CONFLICT (form_id,idempotency_key) DO NOTHING RETURNING id,created_at`,
		f.ID, f.Version, receipt.ReceiptNo, in.UserID, answers, in.IdempotencyKey, digest, s.VerifyFormSource(code, in.Source), expires, now).Scan(&sid, &receipt.CreatedAt)
	if err == pgx.ErrNoRows {
		return nil, formConflict("idempotency_conflict", "提交标识已被使用，请刷新后重试")
	}
	if err != nil {
		return nil, err
	}
	for key, hash := range formKeys(s, f, answers, in.UserID) {
		tag, err := tx.Exec(ctx, `INSERT INTO form_submission_keys(form_id,dimension,digest,submission_id) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, f.ID, key, hash, sid)
		if err != nil {
			return nil, err
		}
		if tag.RowsAffected() == 0 {
			return nil, formConflict("duplicate", "请勿重复报名")
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE forms SET submission_count=submission_count+1 WHERE id=$1`, f.ID); err != nil {
		return nil, err
	}
	return &receipt, tx.Commit(ctx)
}

// Purged rows only preserve aggregate activity, including consumed capacity.
func (s *OpsService) PurgeExpiredFormData(ctx context.Context) (int64, error) {
	var total int64
	for {
		var count int64
		err := s.db.QueryRow(ctx, `WITH expired AS (
   SELECT id FROM form_submissions WHERE expires_at<=now() AND purged_at IS NULL
   ORDER BY expires_at LIMIT 500 FOR UPDATE SKIP LOCKED
  ), cleared AS (
   UPDATE form_submissions s SET answers='{}',user_id=NULL,idempotency_key=NULL,request_digest=NULL,
   note='',void_reason='',purged_at=now() FROM expired e WHERE s.id=e.id RETURNING s.id
  ), dropped AS (
   DELETE FROM form_submission_keys k USING cleared c WHERE k.submission_id=c.id
  ) SELECT count(*) FROM cleared`).Scan(&count)
		if err != nil {
			return total, err
		}
		total += count
		if count < 500 {
			return total, nil
		}
	}
}
