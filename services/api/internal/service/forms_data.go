package service

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type FormSubmission struct {
	ID      int64 `json:"id"`
	Version int   `json:"version"`
	FormReceipt
	Answers    map[string]any `json:"answers"`
	Source     string         `json:"source"`
	Status     string         `json:"status"`
	Note       string         `json:"note"`
	VoidReason string         `json:"void_reason,omitempty"`
	UpdatedAt  time.Time      `json:"updated_at"`
	Design     *FormDesign    `json:"design,omitempty"`
}
type FormStats struct {
	Today   int            `json:"today"`
	Sources map[string]int `json:"sources"`
}
type FormSubmissionPage struct {
	Items  []*FormSubmission `json:"items"`
	Total  int               `json:"total"`
	Stats  FormStats         `json:"stats"`
	Fields []FormOption      `json:"fields"`
}
type SubmissionFilter struct {
	FormID                 int64
	Status, Source, Query  string
	Version, Limit, Offset int
	From, To               *time.Time
	Fields                 []string
	SearchAnswers          bool
}

func (f SubmissionFilter) args() []any {
	return []any{f.FormID, f.Status, f.Source, f.Query, f.Version, f.From, f.To, f.SearchAnswers}
}

const submissionFilter = ` FROM form_submissions s
 WHERE s.form_id=$1 AND (s.expires_at IS NULL OR s.expires_at>now())
 AND ($2='' OR s.status=$2) AND ($3='' OR s.source=$3)
 AND ($4='' OR strpos(lower(s.receipt_no),lower($4))>0
      OR ($8::boolean AND strpos(lower(s.answers::text),lower($4))>0))
 AND ($5=0 OR s.version=$5)
 AND ($6::timestamptz IS NULL OR s.created_at>=$6)
 AND ($7::timestamptz IS NULL OR s.created_at<$7)`
const submissionColumns = `SELECT s.id,s.version,s.receipt_no,s.created_at,s.answers,s.source,s.status,s.note,s.void_reason,s.updated_at`

func readSubmission(row pgx.Row) (*FormSubmission, error) {
	var r FormSubmission
	err := row.Scan(&r.ID, &r.Version, &r.ReceiptNo, &r.CreatedAt, &r.Answers, &r.Source, &r.Status, &r.Note, &r.VoidReason, &r.UpdatedAt)
	return &r, err
}

func answerText(b FormBlock, v any, plain bool) any {
	if b.Type == "checkbox" || b.Type == "select" || b.Type == "radio" || b.Type == "region" && len(b.Options) > 0 {
		label := func(value any) string {
			for _, opt := range b.Options {
				if opt.ID == value {
					return opt.Label
				}
			}
			return ""
		}
		if vals, ok := v.([]any); ok {
			names := []string{}
			for _, item := range vals {
				names = append(names, label(item))
			}
			return strings.Join(names, "、")
		}
		return label(v)
	}
	if b.Type == "consent" {
		if v == true {
			return "已同意"
		}
		return "未勾选"
	}
	if plain {
		return v
	}
	if b.Type == "phone" {
		digits := normalizeFormPhone(fmt.Sprint(v))
		if len(digits) > 8 {
			return digits[:3] + "****" + digits[len(digits)-2:]
		}
	}
	return "***"
}

func (r *FormSubmission) format(d *FormDesign, plain bool) {
	answers := map[string]any{}
	for _, b := range d.Blocks {
		if value, ok := r.Answers[b.ID]; ok && !b.displayOnly() {
			answers[b.ID] = answerText(b, value, plain)
		}
	}
	r.Answers = answers
}

// Use the original version for answer labels and newer labels for shared CSV columns.
func formHistory(ctx context.Context, tx pgx.Tx, f SubmissionFilter) (map[int]*FormDesign, []FormOption, error) {
	rows, err := tx.Query(ctx, `SELECT version,design FROM form_versions WHERE form_id=$1 AND ($2=0 OR version=$2) ORDER BY version DESC`, f.FormID, f.Version)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	versions := map[int]*FormDesign{}
	fields := []FormOption{}
	seen := map[string]bool{}
	labels := map[string]int{}
	for rows.Next() {
		var v int
		var d FormDesign
		if err = rows.Scan(&v, &d); err != nil {
			return nil, nil, err
		}
		versions[v] = &d
		for _, b := range d.Blocks {
			if b.displayOnly() || seen[b.ID] || len(f.Fields) > 0 && !slices.Contains(f.Fields, b.ID) {
				continue
			}
			seen[b.ID] = true
			labels[b.Label]++
			fields = append(fields, FormOption{ID: b.ID, Label: b.Label})
		}
	}
	for i, o := range fields {
		if labels[o.Label] > 1 {
			fields[i].Label += " (" + o.ID + ")"
		}
	}
	return versions, fields, rows.Err()
}

func (s *OpsService) FormSubmissions(ctx context.Context, f SubmissionFilter) (*FormSubmissionPage, error) {
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	versions, fields, err := formHistory(ctx, tx, f)
	if err != nil {
		return nil, err
	}
	page := &FormSubmissionPage{Fields: fields, Items: []*FormSubmission{}, Stats: FormStats{Sources: map[string]int{}}}
	if err = tx.QueryRow(ctx, `SELECT count(*)`+submissionFilter, f.args()...).Scan(&page.Total); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT source,count(*),count(*) FILTER (WHERE created_at>=date_trunc('day',now(),'Asia/Shanghai'))
 FROM form_submissions WHERE form_id=$1 AND status<>'void' GROUP BY source`, f.FormID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var src string
		var count, today int
		if err := rows.Scan(&src, &count, &today); err != nil {
			return nil, err
		}
		page.Stats.Sources[src] = count
		page.Stats.Today += today
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, submissionColumns+submissionFilter+` ORDER BY s.created_at DESC,s.id DESC LIMIT $9 OFFSET $10`, append(f.args(), f.Limit, f.Offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		entry, err := readSubmission(rows)
		if err != nil {
			return nil, err
		}
		entry.format(versions[entry.Version], false)
		page.Items = append(page.Items, entry)
	}
	return page, rows.Err()
}

func (s *OpsService) GetFormSubmission(ctx context.Context, fid, sid int64, plain bool) (*FormSubmission, error) {
	r, err := readSubmission(s.db.QueryRow(ctx, submissionColumns+` FROM form_submissions s WHERE s.form_id=$1 AND s.id=$2 AND (s.expires_at IS NULL OR s.expires_at>now())`, fid, sid))
	if err != nil {
		return nil, err
	}
	if err = s.db.QueryRow(ctx, `SELECT design FROM form_versions WHERE form_id=$1 AND version=$2`, fid, r.Version).Scan(&r.Design); err != nil {
		return nil, err
	}
	r.format(r.Design, plain)
	return r, nil
}

func (s *OpsService) UpdateFormSubmission(ctx context.Context, fid, sid, admin int64, status, note string) error {
	if !slices.Contains([]string{"pending", "contacted", "completed"}, status) || utf8.RuneCountInString(note) > 2000 {
		return formInvalid("请检查跟进状态和备注长度")
	}
	tag, err := s.db.Exec(ctx, `UPDATE form_submissions SET status=$3,note=$4,updated_by=$5,updated_at=now()
 WHERE form_id=$1 AND id=$2 AND status<>'void' AND (expires_at IS NULL OR expires_at>now())`, fid, sid, status, strings.TrimSpace(note), admin)
	if err == nil && tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return err
}

func (s *OpsService) VoidFormSubmission(ctx context.Context, fid, sid, admin int64, reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" || utf8.RuneCountInString(reason) > 500 {
		return formInvalid("作废原因需为 1 至 500 个字符")
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT id FROM forms WHERE id=$1 FOR UPDATE`, fid); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE form_submissions SET status='void',void_reason=$3,updated_by=$4,updated_at=now()
 WHERE form_id=$1 AND id=$2 AND status<>'void' AND (expires_at IS NULL OR expires_at>now())`, fid, sid, reason, admin)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	if _, err = tx.Exec(ctx, `DELETE FROM form_submission_keys WHERE submission_id=$1 AND form_id=$2`, sid, fid); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE forms SET submission_count=submission_count-1 WHERE id=$1`, fid); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func safeFormCSV(s string) string {
	t := strings.TrimSpace(s)
	if strings.HasPrefix(s, "\t") || strings.HasPrefix(s, "\n") || strings.HasPrefix(s, "\r") || t != "" && strings.ContainsRune("=+-@＝＋－＠", []rune(t)[0]) {
		return "'" + s
	}
	if t != "" && t[0] == '0' && len(t) > 1 && strings.Trim(t, "0123456789") == "" {
		return "'" + s
	}
	return s
}

func (s *OpsService) ExportFormSubmissions(ctx context.Context, f SubmissionFilter, out io.Writer) error {
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var total int
	if err = tx.QueryRow(ctx, `SELECT count(*)`+submissionFilter, f.args()...).Scan(&total); err != nil {
		return err
	}
	if total > 20000 {
		return formInvalid("单次导出最多 20000 条，请按时间或版本分段导出")
	}
	versions, fields, err := formHistory(ctx, tx, f)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, submissionColumns+submissionFilter+` ORDER BY s.created_at DESC,s.id DESC`, f.args()...)
	if err != nil {
		return err
	}
	defer rows.Close()
	if _, err = io.WriteString(out, "\uFEFF"); err != nil {
		return err
	}
	w := csv.NewWriter(out)
	w.UseCRLF = true
	header := []string{"报名编号", "报名时间", "版本", "来源", "跟进状态", "备注", "作废原因"}
	for _, field := range fields {
		header = append(header, safeFormCSV(field.Label))
	}
	if err = w.Write(header); err != nil {
		return err
	}
	statuses := map[string]string{"pending": "待跟进", "contacted": "已联系", "completed": "已完成", "void": "已作废"}
	for rows.Next() {
		r, err := readSubmission(rows)
		if err != nil {
			return err
		}
		r.format(versions[r.Version], true)
		values := []string{r.ReceiptNo, r.CreatedAt.Format(time.RFC3339), strconv.Itoa(r.Version), r.Source, statuses[r.Status], r.Note, r.VoidReason}
		for _, field := range fields {
			text := ""
			if v, ok := r.Answers[field.ID]; ok {
				text = fmt.Sprint(v)
			}
			values = append(values, text)
		}
		for i, v := range values {
			values[i] = safeFormCSV(v)
		}
		if err = w.Write(values); err != nil {
			return err
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	w.Flush()
	return w.Error()
}
