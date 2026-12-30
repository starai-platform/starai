package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Money is handled in integer cents. mulRateCents rounds half up: cents × bp / 10000.
func mulRateCents(cents int64, bp int) int64 {
	return (cents*int64(bp) + 5000) / 10000
}

func toCents(v float64) int64 { return int64(math.Round(v * 100)) }

func centsStr(c int64) string {
	sign := ""
	if c < 0 {
		sign, c = "-", -c
	}
	return fmt.Sprintf("%s%d.%02d", sign, c/100, c%100)
}

// commissionShare is one partner's part of an order's commission.
type commissionShare struct {
	PartnerID  int64
	ShareLevel int
	RateBP     int
	Cents      int64
}

// splitCommission applies the rules in specs/partner-commission: the total is base × the
// level-1 rate; a level-2 share is base × its rate (capped at the level-1 rate) and the
// level-1 partner gets the rest. A violation-stopped level-2 partner's share goes to the
// platform; a violation-stopped level-1 partner gets nothing (and neither do its
// level-2 partners, which were stopped with it).
func splitCommission(baseCents int64, beneficiary, parent *partnerRow) []commissionShare {
	violation := func(p *partnerRow) bool {
		return p != nil && p.StopType != nil && *p.StopType == PartnerStopViolation
	}
	if beneficiary.Level == 1 {
		if violation(beneficiary) {
			return nil
		}
		return nonZeroShares(commissionShare{beneficiary.ID, 1, beneficiary.RateBP, mulRateCents(baseCents, beneficiary.RateBP)})
	}
	if parent == nil || violation(parent) {
		return nil
	}
	subBP := beneficiary.RateBP
	if subBP > parent.RateBP {
		subBP = parent.RateBP
	}
	total := mulRateCents(baseCents, parent.RateBP)
	sub := mulRateCents(baseCents, subBP)
	shares := []commissionShare{{parent.ID, 1, parent.RateBP - subBP, total - sub}}
	if !violation(beneficiary) {
		shares = append(shares, commissionShare{beneficiary.ID, 2, subBP, sub})
	}
	return nonZeroShares(shares...)
}

func nonZeroShares(in ...commissionShare) []commissionShare {
	out := in[:0]
	for _, s := range in {
		if s.Cents > 0 {
			out = append(out, s)
		}
	}
	return out
}

// recordOrderCommissionTx creates the commissions of a paid order inside the transaction
// that marks it paid. It reads the order back, so every payment path calls it the same way
// right after the order row says paid. Running it twice for one order changes nothing.
func recordOrderCommissionTx(ctx context.Context, tx pgx.Tx, orderNo string) error {
	var userID int64
	var orderType, currency, status string
	var amount float64
	var paidAt *time.Time
	err := tx.QueryRow(ctx, `SELECT user_id, order_type, amount::float8, currency, status, paid_at FROM orders WHERE order_no=$1`, orderNo).
		Scan(&userID, &orderType, &amount, &currency, &status, &paidAt)
	if err != nil {
		return err
	}
	if status != "paid" || paidAt == nil {
		return nil
	}
	var partnerID int64
	err = tx.QueryRow(ctx, `SELECT partner_id FROM partner_attributions WHERE user_id=$1`, userID).Scan(&partnerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !strings.EqualFold(currency, "USD") {
		log.Printf("partner commission skipped for order %s: currency %s is not USD", orderNo, currency)
		return nil
	}
	beneficiary, err := loadPartner(ctx, tx, partnerID, false)
	if err != nil {
		return err
	}
	var parent *partnerRow
	if beneficiary.ParentID != nil {
		if parent, err = loadPartner(ctx, tx, *beneficiary.ParentID, false); err != nil {
			return err
		}
	}
	base := toCents(amount)
	for _, share := range splitCommission(base, beneficiary, parent) {
		if _, err := tx.Exec(ctx, `
			INSERT INTO partner_commissions (order_no, user_id, partner_id, share_level, order_type, order_amount, currency,
			                                 base_amount, rate_bp, amount, earned_at)
			VALUES ($1,$2,$3,$4,$5,$6::numeric,'USD',$7::numeric,$8,$9::numeric,$10)
			ON CONFLICT (order_no, partner_id) DO NOTHING`,
			orderNo, userID, share.PartnerID, share.ShareLevel, orderType, centsStr(base), centsStr(base), share.RateBP,
			centsStr(share.Cents), *paidAt); err != nil {
			return err
		}
	}
	return nil
}

// mulDivRound returns a × b / c rounded half up, for non-negative values.
func mulDivRound(a, b, c int64) int64 {
	if c == 0 {
		return 0
	}
	return (a*b*2 + c) / (2 * c)
}

// RefundResult reports what a registered refund changed.
type RefundResult struct {
	RefundedTotal float64 `json:"refunded_total"`
	Reduced       int     `json:"reduced"`     // unsettled shares reduced
	ClawedBack    int     `json:"clawed_back"` // settled shares with a clawback for the next statement
}

// RegisterRefund records that an order was refunded through the payment provider and
// reverses its commissions in proportion: unsettled shares are reduced, settled shares get
// a clawback that the next statement deducts. Shares are reversed against the cumulative
// refund, so several partial refunds add up exactly and a full refund reverses all.
func (s *PartnerService) RegisterRefund(ctx context.Context, orderNo string, amount float64, adminID int64, note string) (*RefundResult, error) {
	orderNo = strings.TrimSpace(orderNo)
	cents := toCents(amount)
	if cents <= 0 {
		return nil, partnerErr("退款金额必须大于 0")
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var orderAmount float64
	var status string
	err = tx.QueryRow(ctx, `SELECT amount::float8, status FROM orders WHERE order_no=$1 FOR UPDATE`, orderNo).Scan(&orderAmount, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, partnerErr("订单不存在")
	}
	if err != nil {
		return nil, err
	}
	if status != "paid" {
		return nil, partnerErr("只有已支付的订单可以登记退款")
	}
	orderCents := toCents(orderAmount)
	var before int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(ROUND(SUM(amount)*100),0)::bigint FROM partner_order_refunds WHERE order_no=$1`, orderNo).Scan(&before); err != nil {
		return nil, err
	}
	total := before + cents
	if total > orderCents {
		return nil, partnerErr("累计退款 %s 超过订单金额 %s", centsStr(total), centsStr(orderCents))
	}
	var admin interface{}
	if adminID > 0 {
		admin = adminID
	}
	if _, err := tx.Exec(ctx, `INSERT INTO partner_order_refunds (order_no, amount, admin_id, note) VALUES ($1,$2::numeric,$3,$4)`,
		orderNo, centsStr(cents), admin, strings.TrimSpace(note)); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `
		SELECT c.id, c.partner_id, c.status, ROUND(c.amount*100)::bigint, ROUND(c.refunded_amount*100)::bigint,
		       COALESCE((SELECT ROUND(-SUM(a.amount)*100) FROM partner_adjustments a WHERE a.commission_id=c.id AND a.kind='clawback'),0)::bigint
		FROM partner_commissions c WHERE c.order_no=$1 AND c.status<>'cancelled' ORDER BY c.id FOR UPDATE OF c`, orderNo)
	if err != nil {
		return nil, err
	}
	type share struct {
		id, partner                    int64
		status                         string
		amount, refunded, clawedBefore int64
	}
	var shares []share
	for rows.Next() {
		var sh share
		if err := rows.Scan(&sh.id, &sh.partner, &sh.status, &sh.amount, &sh.refunded, &sh.clawedBefore); err != nil {
			rows.Close()
			return nil, err
		}
		shares = append(shares, sh)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	res := &RefundResult{RefundedTotal: float64(total) / 100}
	for _, sh := range shares {
		target := sh.amount
		if total < orderCents {
			target = mulDivRound(sh.amount, total, orderCents)
		}
		delta := target - sh.refunded - sh.clawedBefore
		if delta <= 0 {
			continue
		}
		if sh.status == "pending" {
			if _, err := tx.Exec(ctx, `
				UPDATE partner_commissions SET refunded_amount = refunded_amount + $1::numeric,
				       status = CASE WHEN refunded_amount + $1::numeric >= amount THEN 'cancelled' ELSE status END
				WHERE id=$2`, centsStr(delta), sh.id); err != nil {
				return nil, err
			}
			res.Reduced++
			continue
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO partner_adjustments (partner_id, kind, amount, order_no, commission_id, reason, admin_id)
			VALUES ($1,'clawback',$2::numeric,$3,$4,'订单退款扣回',$5)`,
			sh.partner, centsStr(-delta), orderNo, sh.id, admin); err != nil {
			return nil, err
		}
		res.ClawedBack++
	}
	return res, tx.Commit(ctx)
}

// AddAdjustment records a manual adjustment (positive or negative) for the partner's next
// statement. A reason is required.
func (s *PartnerService) AddAdjustment(ctx context.Context, partnerID int64, amount float64, reason string, adminID int64) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return partnerErr("调账必须填写原因")
	}
	cents := toCents(amount)
	if cents == 0 {
		return partnerErr("调账金额不能为 0")
	}
	if _, err := loadPartner(ctx, s.db, partnerID, false); err != nil {
		return err
	}
	var admin interface{}
	if adminID > 0 {
		admin = adminID
	}
	_, err := s.db.Exec(ctx, `INSERT INTO partner_adjustments (partner_id, kind, amount, reason, admin_id) VALUES ($1,'manual',$2::numeric,$3,$4)`,
		partnerID, centsStr(cents), reason, admin)
	return err
}
