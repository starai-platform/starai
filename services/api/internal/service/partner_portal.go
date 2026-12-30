package service

import (
	"context"
	"errors"
	"strings"
	"time"
)

// ---- access ----

// PartnerView is what the partner centre shows about the signed-in partner.
type PartnerView struct {
	IsPartner bool        `json:"is_partner"`
	Partner   *PartnerDTO `json:"partner,omitempty"`
	CanManage bool        `json:"can_manage"` // active level-1: may manage level-2 partners
	CanEdit   bool        `json:"can_edit"`   // active: may manage codes
}

func (s *PartnerService) Me(ctx context.Context, userID int64) (*PartnerView, error) {
	p, err := s.partnerForUser(ctx, userID)
	if errors.Is(err, ErrNotPartner) {
		return &PartnerView{}, nil
	}
	if err != nil {
		return nil, err
	}
	d, err := s.partnerDTO(ctx, p.ID, false)
	if err != nil {
		return nil, err
	}
	return &PartnerView{IsPartner: true, Partner: d, CanManage: p.active() && p.Level == 1, CanEdit: p.active()}, nil
}

// access resolves the signed-in partner and the partner it asks about (itself when
// targetPublicID is empty). A level-1 partner may act on its level-2 partners.
func (s *PartnerService) access(ctx context.Context, userID int64, targetPublicID string, write bool) (actor, target *partnerRow, err error) {
	actor, err = s.partnerForUser(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	target = actor
	if t := strings.TrimSpace(targetPublicID); t != "" && t != actor.PublicID {
		if target, err = s.partnerByPublicID(ctx, t); err != nil {
			if errors.Is(err, ErrPartnerNotFound) {
				return nil, nil, ErrPartnerForbidden
			}
			return nil, nil, err
		}
		if !canView(actor, target) {
			return nil, nil, ErrPartnerForbidden
		}
	}
	if write && !actor.active() {
		return nil, nil, partnerErr("代理已停用，只能查看历史数据")
	}
	return actor, target, nil
}

// ---- partner centre actions ----

func (s *PartnerService) PortalCodes(ctx context.Context, userID int64, target string) ([]PartnerCodeDTO, error) {
	_, t, err := s.access(ctx, userID, target, false)
	if err != nil {
		return nil, err
	}
	return s.listCodes(ctx, t.ID)
}

func (s *PartnerService) PortalCreateCode(ctx context.Context, userID int64, target, code, label string) (*PartnerCodeDTO, error) {
	_, t, err := s.access(ctx, userID, target, true)
	if err != nil {
		return nil, err
	}
	return s.CreateCode(ctx, t.ID, code, label)
}

func (s *PartnerService) portalCodeOwner(ctx context.Context, userID, codeID int64) (int64, error) {
	actor, err := s.partnerForUser(ctx, userID)
	if err != nil {
		return 0, err
	}
	if !actor.active() {
		return 0, partnerErr("代理已停用，只能查看历史数据")
	}
	var owner int64
	if err := s.db.QueryRow(ctx, `SELECT partner_id FROM partner_codes WHERE id=$1`, codeID).Scan(&owner); err != nil {
		return 0, partnerErr("推广码不存在")
	}
	t, err := loadPartner(ctx, s.db, owner, false)
	if err != nil {
		return 0, err
	}
	if !canView(actor, t) {
		return 0, ErrPartnerForbidden
	}
	return owner, nil
}

func (s *PartnerService) PortalUpdateCode(ctx context.Context, userID, codeID int64, label string) error {
	owner, err := s.portalCodeOwner(ctx, userID, codeID)
	if err != nil {
		return err
	}
	return s.UpdateCodeLabel(ctx, owner, codeID, label)
}

func (s *PartnerService) PortalDisableCode(ctx context.Context, userID, codeID int64) error {
	owner, err := s.portalCodeOwner(ctx, userID, codeID)
	if err != nil {
		return err
	}
	return s.DisableCode(ctx, owner, codeID)
}

func (s *PartnerService) manager(ctx context.Context, userID int64) (*partnerRow, error) {
	actor, err := s.partnerForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if actor.Level != 1 {
		return nil, ErrPartnerForbidden
	}
	if !actor.active() {
		return nil, partnerErr("代理已停用，只能查看历史数据")
	}
	return actor, nil
}

func (s *PartnerService) managedSub(ctx context.Context, userID int64, subPublicID string) (*partnerRow, error) {
	actor, err := s.manager(ctx, userID)
	if err != nil {
		return nil, err
	}
	sub, err := s.partnerByPublicID(ctx, subPublicID)
	if err != nil || sub.ParentID == nil || *sub.ParentID != actor.ID {
		return nil, ErrPartnerForbidden
	}
	return sub, nil
}

// PortalSubs lists the level-2 partners of a level-1 partner (stopped ones too).
func (s *PartnerService) PortalSubs(ctx context.Context, userID int64) ([]PartnerDTO, error) {
	actor, err := s.partnerForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if actor.Level != 1 {
		return nil, ErrPartnerForbidden
	}
	return s.childDTOs(ctx, actor.ID, false)
}

func (s *PartnerService) childDTOs(ctx context.Context, parentID int64, unmasked bool) ([]PartnerDTO, error) {
	rows, err := s.db.Query(ctx, `SELECT id FROM partners WHERE parent_id=$1 ORDER BY id`, parentID)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	out := []PartnerDTO{}
	for _, id := range ids {
		d, err := s.partnerDTO(ctx, id, unmasked)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

func (s *PartnerService) PortalCreateSub(ctx context.Context, userID int64, name string, rateBP int) (*PartnerDTO, error) {
	actor, err := s.manager(ctx, userID)
	if err != nil {
		return nil, err
	}
	return s.CreateSubPartner(ctx, actor.ID, name, rateBP)
}

func (s *PartnerService) PortalUpdateSub(ctx context.Context, userID int64, subPublicID, name string, rateBP *int) (*PartnerDTO, error) {
	sub, err := s.managedSub(ctx, userID, subPublicID)
	if err != nil {
		return nil, err
	}
	if n := strings.TrimSpace(name); n != "" && n != sub.Name {
		if len([]rune(n)) > 64 {
			return nil, partnerErr("名称不超过 64 个字")
		}
		if _, err := s.db.Exec(ctx, `UPDATE partners SET name=$1, updated_at=now() WHERE id=$2`, n, sub.ID); err != nil {
			return nil, err
		}
	}
	if rateBP != nil {
		actor, _ := s.partnerForUser(ctx, userID)
		return s.UpdateRate(ctx, sub.ID, *rateBP, "partner", *actor.UserID)
	}
	return s.partnerDTO(ctx, sub.ID, false)
}

func (s *PartnerService) PortalInvite(ctx context.Context, userID int64, subPublicID string) (string, error) {
	sub, err := s.managedSub(ctx, userID, subPublicID)
	if err != nil {
		return "", err
	}
	return s.CreateInvite(ctx, sub.ID)
}

// PortalStopSub lets a level-1 partner stop one of its level-2 partners (normal stop only).
func (s *PartnerService) PortalStopSub(ctx context.Context, userID int64, subPublicID string) error {
	sub, err := s.managedSub(ctx, userID, subPublicID)
	if err != nil {
		return err
	}
	return s.StopPartner(ctx, sub.ID, PartnerStopNormal)
}

// ---- statistics ----

// StatsRange is a [From, To) window in UTC.
type StatsRange struct {
	From time.Time
	To   time.Time
}

type PartnerStatsRow struct {
	Key           string   `json:"key"`   // partner public id, code, or bucket date
	Label         string   `json:"label"` // partner name, code label, or bucket
	Registrations int      `json:"registrations"`
	PayingUsers   int      `json:"paying_users"`
	PaidAmount    float64  `json:"paid_amount"`
	Commission    float64  `json:"commission"`              // the row partner's own commission
	MyCommission  *float64 `json:"my_commission,omitempty"` // level-1 view: its share from the row's users
}

type PartnerStats struct {
	Totals   PartnerStatsRow   `json:"totals"`
	Partners []PartnerStatsRow `json:"partners,omitempty"` // level-1 view: itself and each level-2
	Codes    []PartnerStatsRow `json:"codes"`
	Series   []PartnerStatsRow `json:"series"`
}

// statsSQL computes the figures for the users attributed to the partners in $1 (array),
// within [$2, $3). Commission is the commission of partner $4 on those users.
const statsSQL = `
WITH au AS (SELECT user_id, code_id, partner_id, created_at FROM partner_attributions WHERE partner_id = ANY($1)),
paid AS (
  SELECT o.user_id, o.order_no, o.amount - COALESCE((SELECT SUM(r.amount) FROM partner_order_refunds r WHERE r.order_no=o.order_no),0) AS net, o.paid_at
  FROM orders o JOIN au ON au.user_id=o.user_id
  WHERE o.status='paid' AND o.paid_at >= $2 AND o.paid_at < $3)
SELECT
  (SELECT count(*) FROM au WHERE created_at >= $2 AND created_at < $3),
  (SELECT count(DISTINCT user_id) FROM paid),
  (SELECT COALESCE(SUM(net),0)::float8 FROM paid),
  (SELECT COALESCE(SUM(c.amount - c.refunded_amount),0)::float8 FROM partner_commissions c JOIN au ON au.user_id=c.user_id
    WHERE c.partner_id=$4 AND c.status<>'cancelled' AND c.earned_at >= $2 AND c.earned_at < $3)`

func (s *PartnerService) statsFor(ctx context.Context, partners []int64, commissionOf int64, r StatsRange) (PartnerStatsRow, error) {
	var row PartnerStatsRow
	err := s.db.QueryRow(ctx, statsSQL, partners, r.From, r.To, commissionOf).
		Scan(&row.Registrations, &row.PayingUsers, &row.PaidAmount, &row.Commission)
	return row, err
}

func (s *PartnerService) treeIDs(ctx context.Context, p *partnerRow) ([]int64, error) {
	ids := []int64{p.ID}
	if p.Level != 1 {
		return ids, nil
	}
	rows, err := s.db.Query(ctx, `SELECT id FROM partners WHERE parent_id=$1 ORDER BY id`, p.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// Stats returns the figures of a partner for the range. granularity is "day" or "month".
func (s *PartnerService) Stats(ctx context.Context, userID int64, target string, r StatsRange, granularity string) (*PartnerStats, error) {
	_, t, err := s.access(ctx, userID, target, false)
	if err != nil {
		return nil, err
	}
	return s.statsOf(ctx, t, r, granularity, true)
}

func (s *PartnerService) statsOf(ctx context.Context, t *partnerRow, r StatsRange, granularity string, breakdown bool) (*PartnerStats, error) {
	if !r.To.After(r.From) {
		return nil, partnerErr("统计时间范围无效")
	}
	if r.To.Sub(r.From) > 3*366*24*time.Hour {
		return nil, partnerErr("统计时间范围不能超过 3 年")
	}
	ids, err := s.treeIDs(ctx, t)
	if err != nil {
		return nil, err
	}
	out := &PartnerStats{Codes: []PartnerStatsRow{}, Series: []PartnerStatsRow{}}
	if out.Totals, err = s.statsFor(ctx, ids, t.ID, r); err != nil {
		return nil, err
	}
	out.Totals.Key, out.Totals.Label = t.PublicID, t.Name
	if breakdown && t.Level == 1 {
		rows, err := s.db.Query(ctx, `SELECT id, public_id, name FROM partners WHERE id = ANY($1) ORDER BY level, id`, ids)
		if err != nil {
			return nil, err
		}
		type pr struct {
			id         int64
			pub, label string
		}
		var list []pr
		for rows.Next() {
			var x pr
			if err := rows.Scan(&x.id, &x.pub, &x.label); err != nil {
				rows.Close()
				return nil, err
			}
			list = append(list, x)
		}
		rows.Close()
		for _, x := range list {
			row, err := s.statsFor(ctx, []int64{x.id}, x.id, r)
			if err != nil {
				return nil, err
			}
			row.Key, row.Label = x.pub, x.label
			if x.id != t.ID {
				mine, err := s.statsFor(ctx, []int64{x.id}, t.ID, r)
				if err != nil {
					return nil, err
				}
				row.MyCommission = &mine.Commission
			}
			out.Partners = append(out.Partners, row)
		}
	}
	// Per code: registrations and payments of users who signed up with the code.
	codeRows, err := s.db.Query(ctx, `
		WITH au AS (SELECT a.user_id, a.code_id, a.created_at FROM partner_attributions a WHERE a.partner_id=$1),
		paid AS (SELECT o.user_id, o.amount - COALESCE((SELECT SUM(r.amount) FROM partner_order_refunds r WHERE r.order_no=o.order_no),0) AS net
		         FROM orders o JOIN au ON au.user_id=o.user_id WHERE o.status='paid' AND o.paid_at >= $2 AND o.paid_at < $3)
		SELECT c.code, c.label,
		  (SELECT count(*) FROM au WHERE au.code_id=c.id AND au.created_at >= $2 AND au.created_at < $3),
		  (SELECT count(DISTINCT p.user_id) FROM paid p JOIN au ON au.user_id=p.user_id WHERE au.code_id=c.id),
		  (SELECT COALESCE(SUM(p.net),0)::float8 FROM paid p JOIN au ON au.user_id=p.user_id WHERE au.code_id=c.id),
		  (SELECT COALESCE(SUM(cm.amount - cm.refunded_amount),0)::float8 FROM partner_commissions cm JOIN au ON au.user_id=cm.user_id
		    WHERE au.code_id=c.id AND cm.partner_id=$1 AND cm.status<>'cancelled' AND cm.earned_at >= $2 AND cm.earned_at < $3)
		FROM partner_codes c WHERE c.partner_id=$1 ORDER BY c.id`, t.ID, r.From, r.To)
	if err != nil {
		return nil, err
	}
	for codeRows.Next() {
		var row PartnerStatsRow
		if err := codeRows.Scan(&row.Key, &row.Label, &row.Registrations, &row.PayingUsers, &row.PaidAmount, &row.Commission); err != nil {
			codeRows.Close()
			return nil, err
		}
		out.Codes = append(out.Codes, row)
	}
	codeRows.Close()
	if err := codeRows.Err(); err != nil {
		return nil, err
	}
	step := func(t time.Time) time.Time { return t.AddDate(0, 0, 1) }
	format := "2006-01-02"
	start := time.Date(r.From.Year(), r.From.Month(), r.From.Day(), 0, 0, 0, 0, time.UTC)
	if granularity == "month" {
		step = func(t time.Time) time.Time { return t.AddDate(0, 1, 0) }
		format = "2006-01"
		start = monthStart(r.From)
	} else if r.To.Sub(r.From) > 400*24*time.Hour {
		return nil, partnerErr("按日统计的范围不能超过 400 天")
	}
	for b := start; b.Before(r.To); b = step(b) {
		from, to := b, step(b)
		if from.Before(r.From) {
			from = r.From
		}
		if to.After(r.To) {
			to = r.To
		}
		row, err := s.statsFor(ctx, ids, t.ID, StatsRange{from, to})
		if err != nil {
			return nil, err
		}
		row.Key, row.Label = b.Format(format), b.Format(format)
		out.Series = append(out.Series, row)
	}
	return out, nil
}

// ---- users ----

type PartnerUserDTO struct {
	User         string    `json:"user"` // masked
	RegisteredAt time.Time `json:"registered_at"`
	Code         string    `json:"code"`
	PartnerName  string    `json:"partner_name"`
	Paid         bool      `json:"paid"`
	PaidTotal    float64   `json:"paid_total"`
	Source       string    `json:"source"`
	Flagged      *bool     `json:"flagged,omitempty"`        // admin only
	UserPublicID string    `json:"user_public_id,omitempty"` // admin only
	SignupIP     string    `json:"signup_ip,omitempty"`      // admin only
}

func (s *PartnerService) PortalUsers(ctx context.Context, userID int64, target string, page, pageSize int) ([]PartnerUserDTO, int, error) {
	_, t, err := s.access(ctx, userID, target, false)
	if err != nil {
		return nil, 0, err
	}
	return s.attributedUsers(ctx, t, page, pageSize, false, false)
}

func normalizePage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	return page, pageSize
}

func (s *PartnerService) attributedUsers(ctx context.Context, t *partnerRow, page, pageSize int, admin, flaggedOnly bool) ([]PartnerUserDTO, int, error) {
	page, pageSize = normalizePage(page, pageSize)
	ids, err := s.treeIDs(ctx, t)
	if err != nil {
		return nil, 0, err
	}
	where := `a.partner_id = ANY($1)`
	if flaggedOnly {
		where += ` AND a.flagged`
	}
	var total int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM partner_attributions a WHERE `+where, ids).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT `+userLabelSQL+`, u.public_id, u.created_at, c.code, p.name, a.source, a.flagged, a.signup_ip,
		       COALESCE((SELECT SUM(o.amount) FROM orders o WHERE o.user_id=u.id AND o.status='paid'),0)::float8
		       - COALESCE((SELECT SUM(r.amount) FROM partner_order_refunds r JOIN orders o ON o.order_no=r.order_no WHERE o.user_id=u.id),0)::float8,
		       EXISTS (SELECT 1 FROM orders o WHERE o.user_id=u.id AND o.status='paid')
		FROM partner_attributions a
		JOIN users u ON u.id=a.user_id
		JOIN partner_codes c ON c.id=a.code_id
		JOIN partners p ON p.id=a.partner_id
		WHERE `+where+` ORDER BY a.created_at DESC, a.user_id DESC LIMIT $2 OFFSET $3`, ids, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []PartnerUserDTO{}
	for rows.Next() {
		var d PartnerUserDTO
		var label, pub, ip string
		var flagged bool
		if err := rows.Scan(&label, &pub, &d.RegisteredAt, &d.Code, &d.PartnerName, &d.Source, &flagged, &ip, &d.PaidTotal, &d.Paid); err != nil {
			return nil, 0, err
		}
		d.User = maskUserLabel(label)
		if admin {
			d.User = label
			d.UserPublicID = pub
			d.Flagged = &flagged
			d.SignupIP = ip
		}
		out = append(out, d)
	}
	return out, total, rows.Err()
}

// ---- commissions, statements, balance ----

type PartnerCommissionDTO struct {
	ID          int64     `json:"id"`
	OrderNo     string    `json:"order_no"` // masked outside the admin views
	User        string    `json:"user"`
	PartnerName string    `json:"partner_name"`
	ShareLevel  int       `json:"share_level"`
	OrderType   string    `json:"order_type"`
	OrderAmount float64   `json:"order_amount"`
	BaseAmount  float64   `json:"base_amount"`
	RatePercent float64   `json:"rate_percent"`
	Amount      float64   `json:"amount"`
	Refunded    float64   `json:"refunded"`
	Net         float64   `json:"net"`
	Status      string    `json:"status"`
	EarnedAt    time.Time `json:"earned_at"`
	StatementID *string   `json:"statement_id,omitempty"`
}

func maskOrderNo(no string) string {
	r := []rune(no)
	if len(r) <= 6 {
		return no
	}
	return "***" + string(r[len(r)-6:])
}

type CommissionFilter struct {
	PartnerIDs  []int64
	Status      string
	OrderNo     string
	StatementID int64
	Page        int
	PageSize    int
}

func (s *PartnerService) listCommissions(ctx context.Context, f CommissionFilter, admin bool) ([]PartnerCommissionDTO, int, error) {
	page, pageSize := normalizePage(f.Page, f.PageSize)
	where := []string{"TRUE"}
	args := []interface{}{}
	add := func(cond string, v interface{}) {
		args = append(args, v)
		where = append(where, strings.ReplaceAll(cond, "?", "$"+itoa(len(args))))
	}
	if f.PartnerIDs != nil {
		add("c.partner_id = ANY(?)", f.PartnerIDs)
	}
	if f.Status != "" {
		add("c.status = ?", f.Status)
	}
	if f.OrderNo != "" {
		add("c.order_no = ?", strings.TrimSpace(f.OrderNo))
	}
	if f.StatementID > 0 {
		add("c.statement_id = ?", f.StatementID)
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM partner_commissions c WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, pageSize, (page-1)*pageSize)
	rows, err := s.db.Query(ctx, `
		SELECT c.id, c.order_no, `+userLabelSQL+`, p.name, c.share_level, c.order_type, c.order_amount::float8, c.base_amount::float8,
		       c.rate_bp, c.amount::float8, c.refunded_amount::float8, c.status, c.earned_at, st.public_id
		FROM partner_commissions c JOIN users u ON u.id=c.user_id JOIN partners p ON p.id=c.partner_id
		LEFT JOIN partner_statements st ON st.id=c.statement_id
		WHERE `+cond+` ORDER BY c.earned_at DESC, c.id DESC LIMIT $`+itoa(len(args)-1)+` OFFSET $`+itoa(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []PartnerCommissionDTO{}
	for rows.Next() {
		var d PartnerCommissionDTO
		var label string
		var bp int
		if err := rows.Scan(&d.ID, &d.OrderNo, &label, &d.PartnerName, &d.ShareLevel, &d.OrderType, &d.OrderAmount, &d.BaseAmount,
			&bp, &d.Amount, &d.Refunded, &d.Status, &d.EarnedAt, &d.StatementID); err != nil {
			return nil, 0, err
		}
		d.RatePercent = float64(bp) / 100
		d.Net = float64(toCents(d.Amount)-toCents(d.Refunded)) / 100
		if admin {
			d.User = label
		} else {
			d.User = maskUserLabel(label)
			d.OrderNo = maskOrderNo(d.OrderNo)
		}
		out = append(out, d)
	}
	return out, total, rows.Err()
}

func (s *PartnerService) PortalCommissions(ctx context.Context, userID int64, target, status string, page, pageSize int) ([]PartnerCommissionDTO, int, error) {
	_, t, err := s.access(ctx, userID, target, false)
	if err != nil {
		return nil, 0, err
	}
	return s.listCommissions(ctx, CommissionFilter{PartnerIDs: []int64{t.ID}, Status: status, Page: page, PageSize: pageSize}, false)
}

type PartnerStatementDTO struct {
	PublicID        string     `json:"public_id"`
	PartnerPublicID string     `json:"partner_public_id"`
	PartnerName     string     `json:"partner_name"`
	PartnerLevel    int        `json:"partner_level"`
	Period          string     `json:"period"` // YYYY-MM
	CommissionTotal float64    `json:"commission_total"`
	ClawbackTotal   float64    `json:"clawback_total"`
	AdjustmentTotal float64    `json:"adjustment_total"`
	SettleAmount    float64    `json:"settle_amount"`
	Status          string     `json:"status"`
	CreatedAt       time.Time  `json:"created_at"`
	PostedAt        *time.Time `json:"posted_at,omitempty"`
}

type PartnerAdjustmentDTO struct {
	Kind      string    `json:"kind"`
	Amount    float64   `json:"amount"`
	OrderNo   *string   `json:"order_no,omitempty"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
}

type PartnerStatementDetail struct {
	Statement   PartnerStatementDTO    `json:"statement"`
	Commissions []PartnerCommissionDTO `json:"commissions"`
	Adjustments []PartnerAdjustmentDTO `json:"adjustments"`
}

type StatementFilter struct {
	PartnerIDs []int64
	Status     string
	Period     string // YYYY-MM
	Page       int
	PageSize   int
}

const statementCols = `st.public_id, p.public_id, p.name, p.level, to_char(st.period,'YYYY-MM'), st.commission_total::float8, st.clawback_total::float8,
	st.adjustment_total::float8, st.settle_amount::float8, st.status, st.created_at, st.posted_at`

func scanStatement(row interface{ Scan(...interface{}) error }) (PartnerStatementDTO, error) {
	var d PartnerStatementDTO
	err := row.Scan(&d.PublicID, &d.PartnerPublicID, &d.PartnerName, &d.PartnerLevel, &d.Period, &d.CommissionTotal, &d.ClawbackTotal,
		&d.AdjustmentTotal, &d.SettleAmount, &d.Status, &d.CreatedAt, &d.PostedAt)
	return d, err
}

func (s *PartnerService) listStatements(ctx context.Context, f StatementFilter) ([]PartnerStatementDTO, int, error) {
	page, pageSize := normalizePage(f.Page, f.PageSize)
	where := []string{"TRUE"}
	args := []interface{}{}
	add := func(cond string, v interface{}) {
		args = append(args, v)
		where = append(where, strings.ReplaceAll(cond, "?", "$"+itoa(len(args))))
	}
	if f.PartnerIDs != nil {
		add("st.partner_id = ANY(?)", f.PartnerIDs)
	}
	if f.Status != "" {
		add("st.status = ?", f.Status)
	}
	if f.Period != "" {
		add("to_char(st.period,'YYYY-MM') = ?", f.Period)
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM partner_statements st WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, pageSize, (page-1)*pageSize)
	rows, err := s.db.Query(ctx, `SELECT `+statementCols+` FROM partner_statements st JOIN partners p ON p.id=st.partner_id
		WHERE `+cond+` ORDER BY st.period DESC, p.level, st.id LIMIT $`+itoa(len(args)-1)+` OFFSET $`+itoa(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []PartnerStatementDTO{}
	for rows.Next() {
		d, err := scanStatement(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, d)
	}
	return out, total, rows.Err()
}

func (s *PartnerService) PortalStatements(ctx context.Context, userID int64, target string, page, pageSize int) ([]PartnerStatementDTO, int, error) {
	// "all" asks for the partner itself and all its level-2 partners.
	all := strings.TrimSpace(target) == "all"
	if all {
		target = ""
	}
	actor, t, err := s.access(ctx, userID, target, false)
	if err != nil {
		return nil, 0, err
	}
	ids := []int64{t.ID}
	if all && actor.Level == 1 {
		if ids, err = s.treeIDs(ctx, actor); err != nil {
			return nil, 0, err
		}
	}
	return s.listStatements(ctx, StatementFilter{PartnerIDs: ids, Page: page, PageSize: pageSize})
}

// statementDetail loads a statement with all its commissions and adjustments.
func (s *PartnerService) statementDetail(ctx context.Context, publicID string, admin bool) (*PartnerStatementDetail, int64, error) {
	var stmtID, partnerID int64
	row := s.db.QueryRow(ctx, `SELECT st.id, st.partner_id, `+statementCols+` FROM partner_statements st JOIN partners p ON p.id=st.partner_id WHERE st.public_id=$1`, publicID)
	var d PartnerStatementDTO
	err := row.Scan(&stmtID, &partnerID, &d.PublicID, &d.PartnerPublicID, &d.PartnerName, &d.PartnerLevel, &d.Period, &d.CommissionTotal,
		&d.ClawbackTotal, &d.AdjustmentTotal, &d.SettleAmount, &d.Status, &d.CreatedAt, &d.PostedAt)
	if err != nil {
		return nil, 0, partnerErr("对账单不存在")
	}
	comms, _, err := s.listCommissions(ctx, CommissionFilter{StatementID: stmtID, Page: 1, PageSize: 100}, admin)
	if err != nil {
		return nil, 0, err
	}
	// listCommissions pages at 100; statements can be larger.
	for page := 2; len(comms) == (page-1)*100; page++ {
		more, _, err := s.listCommissions(ctx, CommissionFilter{StatementID: stmtID, Page: page, PageSize: 100}, admin)
		if err != nil {
			return nil, 0, err
		}
		comms = append(comms, more...)
		if len(more) == 0 {
			break
		}
	}
	rows, err := s.db.Query(ctx, `SELECT kind, amount::float8, order_no, reason, created_at FROM partner_adjustments WHERE statement_id=$1 ORDER BY id`, stmtID)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	adjs := []PartnerAdjustmentDTO{}
	for rows.Next() {
		var a PartnerAdjustmentDTO
		if err := rows.Scan(&a.Kind, &a.Amount, &a.OrderNo, &a.Reason, &a.CreatedAt); err != nil {
			return nil, 0, err
		}
		if !admin && a.OrderNo != nil {
			m := maskOrderNo(*a.OrderNo)
			a.OrderNo = &m
		}
		adjs = append(adjs, a)
	}
	return &PartnerStatementDetail{Statement: d, Commissions: comms, Adjustments: adjs}, partnerID, rows.Err()
}

func (s *PartnerService) PortalStatement(ctx context.Context, userID int64, publicID string) (*PartnerStatementDetail, error) {
	actor, err := s.partnerForUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	d, partnerID, err := s.statementDetail(ctx, publicID, false)
	if err != nil {
		return nil, err
	}
	owner, err := loadPartner(ctx, s.db, partnerID, false)
	if err != nil {
		return nil, err
	}
	if !canView(actor, owner) {
		return nil, ErrPartnerForbidden
	}
	return d, nil
}

type PartnerBalanceTxDTO struct {
	Amount       float64   `json:"amount"`
	BalanceAfter float64   `json:"balance_after"`
	Remark       string    `json:"remark"`
	StatementID  *string   `json:"statement_id,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

type PartnerBalanceDTO struct {
	Balance      float64               `json:"balance"`
	Unsettled    float64               `json:"unsettled"` // pending commissions + open adjustments
	Frozen       bool                  `json:"frozen"`
	Transactions []PartnerBalanceTxDTO `json:"transactions"`
	Total        int                   `json:"total"`
}

func (s *PartnerService) balanceOf(ctx context.Context, p *partnerRow, page, pageSize int) (*PartnerBalanceDTO, error) {
	page, pageSize = normalizePage(page, pageSize)
	out := &PartnerBalanceDTO{Transactions: []PartnerBalanceTxDTO{}, Frozen: p.StopType != nil && *p.StopType == PartnerStopViolation}
	if err := s.db.QueryRow(ctx, `
		SELECT COALESCE((SELECT balance::float8 FROM partner_balances WHERE partner_id=$1),0),
		       COALESCE((SELECT SUM(amount - refunded_amount) FROM partner_commissions WHERE partner_id=$1 AND status='pending'),0)::float8
		       + COALESCE((SELECT SUM(amount) FROM partner_adjustments WHERE partner_id=$1 AND statement_id IS NULL),0)::float8,
		       (SELECT count(*) FROM partner_balance_transactions WHERE partner_id=$1)`, p.ID).Scan(&out.Balance, &out.Unsettled, &out.Total); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT t.amount::float8, t.balance_after::float8, t.remark, st.public_id, t.created_at
		FROM partner_balance_transactions t LEFT JOIN partner_statements st ON st.id=t.statement_id
		WHERE t.partner_id=$1 ORDER BY t.id DESC LIMIT $2 OFFSET $3`, p.ID, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var t PartnerBalanceTxDTO
		if err := rows.Scan(&t.Amount, &t.BalanceAfter, &t.Remark, &t.StatementID, &t.CreatedAt); err != nil {
			return nil, err
		}
		out.Transactions = append(out.Transactions, t)
	}
	return out, rows.Err()
}

func (s *PartnerService) PortalBalance(ctx context.Context, userID int64, target string, page, pageSize int) (*PartnerBalanceDTO, error) {
	_, t, err := s.access(ctx, userID, target, false)
	if err != nil {
		return nil, err
	}
	return s.balanceOf(ctx, t, page, pageSize)
}
