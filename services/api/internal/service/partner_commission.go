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
