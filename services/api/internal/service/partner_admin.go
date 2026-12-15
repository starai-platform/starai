package service

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// AdminPartnerRow is one line of the admin partner list, with lifetime totals.
type AdminPartnerRow struct {
	PartnerDTO
	Codes           int     `json:"codes"`
	Subs            int     `json:"subs"`
	Registrations   int     `json:"registrations"`
	PaidAmount      float64 `json:"paid_amount"`      // lifetime, net of registered refunds
	CommissionTotal float64 `json:"commission_total"` // lifetime, net of refunds
	Balance         float64 `json:"balance"`
	Flagged         int     `json:"flagged"`
}

type AdminPartnerFilter struct {
	Level    int
	Status   string
	Search   string
	ParentID string
	Page     int
	PageSize int
}

func (s *PartnerService) AdminListPartners(ctx context.Context, f AdminPartnerFilter) ([]AdminPartnerRow, int, error) {
	page, pageSize := normalizePage(f.Page, f.PageSize)
	where := []string{"TRUE"}
	args := []interface{}{}
	add := func(cond string, v interface{}) {
		args = append(args, v)
		where = append(where, strings.ReplaceAll(cond, "?", "$"+itoa(len(args))))
	}
	if f.Level == 1 || f.Level == 2 {
		add("p.level = ?", f.Level)
	}
	if f.Status != "" {
		add("p.status = ?", f.Status)
	}
	if f.ParentID != "" {
		add("p.parent_id = (SELECT id FROM partners WHERE public_id = ?)", f.ParentID)
	}
	if q := strings.TrimSpace(f.Search); q != "" {
		args = append(args, q)
		n := "$" + itoa(len(args))
		where = append(where, `(p.name ILIKE '%'||`+n+`||'%' OR p.public_id = `+n+
			` OR EXISTS (SELECT 1 FROM users u WHERE u.id=p.user_id AND u.public_id=`+n+`)`+
			` OR EXISTS (SELECT 1 FROM auth_identities ai WHERE ai.user_id=p.user_id AND ai.provider='email' AND ai.identifier ILIKE '%'||`+n+`||'%')`+
			` OR EXISTS (SELECT 1 FROM partner_codes pc WHERE pc.partner_id=p.id AND pc.code = upper(`+n+`)))`)
	}
	cond := strings.Join(where, " AND ")
	var total int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM partners p WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, pageSize, (page-1)*pageSize)
	rows, err := s.db.Query(ctx, `
		SELECT p.id,
		  (SELECT count(*) FROM partner_codes WHERE partner_id=p.id),
		  (SELECT count(*) FROM partners c WHERE c.parent_id=p.id),
		  (SELECT count(*) FROM partner_attributions a WHERE a.partner_id=p.id OR EXISTS (SELECT 1 FROM partners c WHERE c.id=a.partner_id AND c.parent_id=p.id)),
		  COALESCE((SELECT SUM(o.amount) FROM orders o JOIN partner_attributions a ON a.user_id=o.user_id WHERE (a.partner_id=p.id OR EXISTS (SELECT 1 FROM partners c WHERE c.id=a.partner_id AND c.parent_id=p.id)) AND o.status='paid'),0)::float8
		   - COALESCE((SELECT SUM(r.amount) FROM partner_order_refunds r JOIN orders o ON o.order_no=r.order_no JOIN partner_attributions a ON a.user_id=o.user_id WHERE (a.partner_id=p.id OR EXISTS (SELECT 1 FROM partners c WHERE c.id=a.partner_id AND c.parent_id=p.id))),0)::float8,
		  COALESCE((SELECT SUM(amount - refunded_amount) FROM partner_commissions WHERE partner_id=p.id AND status<>'cancelled'),0)::float8
		   + COALESCE((SELECT SUM(amount) FROM partner_adjustments WHERE partner_id=p.id AND kind='clawback'),0)::float8,
		  COALESCE((SELECT balance FROM partner_balances WHERE partner_id=p.id),0)::float8,
		  (SELECT count(*) FROM partner_attributions a WHERE (a.partner_id=p.id OR EXISTS (SELECT 1 FROM partners c WHERE c.id=a.partner_id AND c.parent_id=p.id)) AND a.flagged)
		FROM partners p WHERE `+cond+` ORDER BY p.created_at DESC, p.id DESC LIMIT $`+itoa(len(args)-1)+` OFFSET $`+itoa(len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	type agg struct {
		id                         int64
		codes, subs, regs, flagged int
		paid, commission, balance  float64
	}
	var list []agg
	for rows.Next() {
		var a agg
		if err := rows.Scan(&a.id, &a.codes, &a.subs, &a.regs, &a.paid, &a.commission, &a.balance, &a.flagged); err != nil {
			rows.Close()
			return nil, 0, err
		}
		list = append(list, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	out := make([]AdminPartnerRow, 0, len(list))
	for _, a := range list {
		d, err := s.partnerDTO(ctx, a.id, true)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, AdminPartnerRow{PartnerDTO: *d, Codes: a.codes, Subs: a.subs, Registrations: a.regs, PaidAmount: a.paid,
			CommissionTotal: a.commission, Balance: a.balance, Flagged: a.flagged})
	}
	return out, total, nil
}

// AdminPartnerDetail is everything the admin detail page shows about one partner.
type AdminPartnerDetail struct {
	Partner PartnerDTO         `json:"partner"`
	Codes   []PartnerCodeDTO   `json:"codes"`
	Subs    []PartnerDTO       `json:"subs"`
	Balance *PartnerBalanceDTO `json:"balance"`
}

func (s *PartnerService) adminPartner(ctx context.Context, publicID string) (*partnerRow, error) {
	p, err := s.partnerByPublicID(ctx, strings.TrimSpace(publicID))
	if err != nil {
		return nil, err
	}
	return p, nil
}

func (s *PartnerService) AdminPartnerDetail(ctx context.Context, publicID string) (*AdminPartnerDetail, error) {
	p, err := s.adminPartner(ctx, publicID)
	if err != nil {
		return nil, err
	}
	d, err := s.partnerDTO(ctx, p.ID, true)
	if err != nil {
		return nil, err
	}
	out := &AdminPartnerDetail{Partner: *d, Subs: []PartnerDTO{}}
	if out.Codes, err = s.listCodes(ctx, p.ID); err != nil {
		return nil, err
	}
	if p.Level == 1 {
		if out.Subs, err = s.childDTOs(ctx, p.ID, true); err != nil {
			return nil, err
		}
	}
	if out.Balance, err = s.balanceOf(ctx, p, 1, 20); err != nil {
		return nil, err
	}
	return out, nil
}

// AdminCreateTopPartner opens a level-1 partner on the account given by public id or e-mail.
func (s *PartnerService) AdminCreateTopPartner(ctx context.Context, account, name string, rateBP int) (*PartnerDTO, error) {
	account = strings.TrimSpace(account)
	if strings.Contains(account, "@") {
		var pub string
		err := s.db.QueryRow(ctx, `SELECT u.public_id FROM auth_identities ai JOIN users u ON u.id=ai.user_id WHERE ai.provider='email' AND ai.identifier=$1`,
			strings.ToLower(account)).Scan(&pub)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, partnerErr("没有找到该邮箱的用户")
		}
		if err != nil {
			return nil, err
		}
		account = pub
	}
	return s.CreateTopPartner(ctx, account, name, rateBP)
}

func (s *PartnerService) AdminUpdateRate(ctx context.Context, publicID string, rateBP int, adminID int64) (*PartnerDTO, int, error) {
	p, err := s.adminPartner(ctx, publicID)
	if err != nil {
		return nil, 0, err
	}
	d, err := s.UpdateRate(ctx, p.ID, rateBP, "admin", adminID)
	return d, p.RateBP, err
}

func (s *PartnerService) AdminStop(ctx context.Context, publicID, stopType string) error {
	p, err := s.adminPartner(ctx, publicID)
	if err != nil {
		return err
	}
	return s.StopPartner(ctx, p.ID, stopType)
}

func (s *PartnerService) AdminAdjust(ctx context.Context, publicID string, amount float64, reason string, adminID int64) error {
	p, err := s.adminPartner(ctx, publicID)
	if err != nil {
		return err
	}
	return s.AddAdjustment(ctx, p.ID, amount, reason, adminID)
}

func (s *PartnerService) AdminUsers(ctx context.Context, publicID string, flaggedOnly bool, page, pageSize int) ([]PartnerUserDTO, int, error) {
	p, err := s.adminPartner(ctx, publicID)
	if err != nil {
		return nil, 0, err
	}
	return s.attributedUsers(ctx, p, page, pageSize, true, flaggedOnly)
}

func (s *PartnerService) AdminStats(ctx context.Context, publicID string, r StatsRange, granularity string) (*PartnerStats, error) {
	p, err := s.adminPartner(ctx, publicID)
	if err != nil {
		return nil, err
	}
	return s.statsOf(ctx, p, r, granularity, true)
}

// resolveAdminPartnerIDs matches either an exact partner public_id or a fuzzy partner name.
// Returning an empty non-nil slice causes ANY($1) to match zero rows cleanly.
func (s *PartnerService) resolveAdminPartnerIDs(ctx context.Context, query string) ([]int64, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}
	rows, err := s.db.Query(ctx, `SELECT id FROM partners WHERE public_id = $1 OR name ILIKE '%'||$1||'%'`, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *PartnerService) AdminCommissions(ctx context.Context, partnerQuery, status, orderNo string, page, pageSize int) ([]PartnerCommissionDTO, int, error) {
	f := CommissionFilter{Status: status, OrderNo: orderNo, Page: page, PageSize: pageSize}
	ids, err := s.resolveAdminPartnerIDs(ctx, partnerQuery)
	if err != nil {
		return nil, 0, err
	}
	f.PartnerIDs = ids
	return s.listCommissions(ctx, f, true)
}

type PartnerRefundDTO struct {
	Amount    float64   `json:"amount"`
	Note      string    `json:"note"`
	CreatedAt time.Time `json:"created_at"`
}

// AdminOrderRefunds lists the refunds registered for an order and its amount.
func (s *PartnerService) AdminOrderRefunds(ctx context.Context, orderNo string) (float64, []PartnerRefundDTO, error) {
	var amount float64
	err := s.db.QueryRow(ctx, `SELECT amount::float8 FROM orders WHERE order_no=$1`, strings.TrimSpace(orderNo)).Scan(&amount)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil, partnerErr("订单不存在")
	}
	if err != nil {
		return 0, nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT amount::float8, note, created_at FROM partner_order_refunds WHERE order_no=$1 ORDER BY id`, strings.TrimSpace(orderNo))
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	out := []PartnerRefundDTO{}
	for rows.Next() {
		var r PartnerRefundDTO
		if err := rows.Scan(&r.Amount, &r.Note, &r.CreatedAt); err != nil {
			return 0, nil, err
		}
		out = append(out, r)
	}
	return amount, out, rows.Err()
}

func (s *PartnerService) AdminStatements(ctx context.Context, partnerQuery, status, period string, page, pageSize int) ([]PartnerStatementDTO, int, error) {
	f := StatementFilter{Status: status, Period: strings.TrimSpace(period), Page: page, PageSize: pageSize}
	ids, err := s.resolveAdminPartnerIDs(ctx, partnerQuery)
	if err != nil {
		return nil, 0, err
	}
	f.PartnerIDs = ids
	return s.listStatements(ctx, f)
}

func (s *PartnerService) AdminStatement(ctx context.Context, publicID string) (*PartnerStatementDetail, error) {
	d, _, err := s.statementDetail(ctx, publicID, true)
	return d, err
}

var orderTypeNames = map[string]string{"recharge": "充值", "plan": "套餐购买", "plan_upgrade": "套餐升级"}

// StatementCSV renders a statement as CSV (UTF-8 with BOM so spreadsheet apps read it).
func (s *PartnerService) StatementCSV(ctx context.Context, publicID string) (string, []byte, error) {
	d, err := s.AdminStatement(ctx, publicID)
	if err != nil {
		return "", nil, err
	}
	var buf bytes.Buffer
	buf.WriteString("\xEF\xBB\xBF")
	w := csv.NewWriter(&buf)
	st := d.Statement
	money := func(v float64) string { return centsStr(toCents(v)) }
	w.Write([]string{"代理", st.PartnerName, "账期", st.Period, "状态", st.Status})
	w.Write([]string{"本期分成", money(st.CommissionTotal), "退款扣回", money(st.ClawbackTotal), "调账", money(st.AdjustmentTotal), "本期结算", money(st.SettleAmount)})
	w.Write(nil)
	w.Write([]string{"订单号", "用户", "付款时间(UTC)", "订单类型", "订单金额(USD)", "计算基数", "比例(%)", "分成", "已冲减", "净额"})
	for _, c := range d.Commissions {
		w.Write([]string{c.OrderNo, c.User, c.EarnedAt.UTC().Format("2006-01-02 15:04:05"), orderTypeNames[c.OrderType],
			money(c.OrderAmount), money(c.BaseAmount), fmt.Sprintf("%g", c.RatePercent), money(c.Amount), money(c.Refunded), money(c.Net)})
	}
	if len(d.Adjustments) > 0 {
		w.Write(nil)
		w.Write([]string{"调整类型", "金额", "订单号", "原因", "时间(UTC)"})
		for _, a := range d.Adjustments {
			order := ""
			if a.OrderNo != nil {
				order = *a.OrderNo
			}
			kind := map[string]string{"clawback": "退款扣回", "manual": "手工调账"}[a.Kind]
			w.Write([]string{kind, money(a.Amount), order, a.Reason, a.CreatedAt.UTC().Format("2006-01-02 15:04:05")})
		}
	}
	w.Flush()
	return fmt.Sprintf("statement-%s-%s.csv", st.Period, st.PartnerPublicID), buf.Bytes(), w.Error()
}
