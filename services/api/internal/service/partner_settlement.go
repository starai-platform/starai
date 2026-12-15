package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/starai/api/internal/util"
)

// monthStart returns 00:00 UTC on the first day of t's month.
func monthStart(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// RunSettlement creates last month's statements once the settlement day (UTC) has come.
// A statement takes every unsettled commission earned before this month and every
// adjustment not yet on a statement. It is safe to run repeatedly and from several API
// instances: each partner is settled under a row lock and has at most one statement per
// month. It returns the number of statements created.
func (s *PartnerService) RunSettlement(ctx context.Context) (int, error) {
	settings, err := s.Settings(ctx)
	if err != nil {
		return 0, err
	}
	now := s.now().UTC()
	if now.Day() < settings.SettlementDay {
		return 0, nil
	}
	cutoff := monthStart(now)
	period := cutoff.AddDate(0, -1, 0)
	rows, err := s.db.Query(ctx, `
		SELECT partner_id FROM partner_commissions WHERE status='pending' AND earned_at < $1
		UNION
		SELECT partner_id FROM partner_adjustments WHERE statement_id IS NULL AND created_at <= $2
		EXCEPT
		SELECT partner_id FROM partner_statements WHERE period = $3`, cutoff, now, period)
	if err != nil {
		return 0, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	created := 0
	var firstErr error
	for _, id := range ids {
		ok, err := s.settlePartner(ctx, id, period, cutoff, now, settings.StatementRequiresApproval)
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("settle partner %d: %w", id, err)
			}
			continue
		}
		if ok {
			created++
		}
	}
	return created, firstErr
}

func (s *PartnerService) settlePartner(ctx context.Context, partnerID int64, period, cutoff, now time.Time, needsApproval bool) (bool, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	p, err := loadPartner(ctx, tx, partnerID, true)
	if err != nil {
		return false, err
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM partner_statements WHERE partner_id=$1 AND period=$2)`, partnerID, period).Scan(&exists); err != nil {
		return false, err
	}
	if exists {
		return false, nil
	}
	// Lock pending commissions and open adjustments before summing so a concurrent
	// RegisterRefund cannot change refunded_amount (or mark settled shares) after we
	// compute the statement total but before we mark rows settled (BUG-01).
	if err := lockPartnerSettlementRows(ctx, tx, partnerID, cutoff, now); err != nil {
		return false, err
	}
	var commissions, clawbacks, manual int64
	var nCommissions, nAdjustments int
	if err := tx.QueryRow(ctx, `
		SELECT count(*), COALESCE(ROUND(SUM(amount - refunded_amount)*100),0)::bigint
		FROM partner_commissions WHERE partner_id=$1 AND status='pending' AND earned_at < $2`, partnerID, cutoff).Scan(&nCommissions, &commissions); err != nil {
		return false, err
	}
	if err := tx.QueryRow(ctx, `
		SELECT count(*),
		       COALESCE(ROUND(SUM(amount) FILTER (WHERE kind='clawback')*100),0)::bigint,
		       COALESCE(ROUND(SUM(amount) FILTER (WHERE kind='manual')*100),0)::bigint
		FROM partner_adjustments WHERE partner_id=$1 AND statement_id IS NULL AND created_at <= $2`, partnerID, now).Scan(&nAdjustments, &clawbacks, &manual); err != nil {
		return false, err
	}
	if nCommissions == 0 && nAdjustments == 0 {
		return false, nil
	}
	status := "posted"
	switch {
	case p.StopType != nil && *p.StopType == PartnerStopViolation:
		status = "withheld"
	case needsApproval:
		status = "pending_approval"
	}
	settle := commissions + clawbacks + manual
	var stmtID int64
	if err := tx.QueryRow(ctx, `
		INSERT INTO partner_statements (public_id, partner_id, period, commission_total, clawback_total, adjustment_total, settle_amount, status, created_at)
		VALUES ($1,$2,$3,$4::numeric,$5::numeric,$6::numeric,$7::numeric,$8,$9) RETURNING id`,
		util.NewPublicID("pst"), partnerID, period, centsStr(commissions), centsStr(clawbacks), centsStr(manual), centsStr(settle), status, now).Scan(&stmtID); err != nil {
		if isUniqueViolation(err, "partner_statements_once") {
			return false, nil
		}
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE partner_commissions SET status='settled', statement_id=$1 WHERE partner_id=$2 AND status='pending' AND earned_at < $3`, stmtID, partnerID, cutoff); err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE partner_adjustments SET statement_id=$1 WHERE partner_id=$2 AND statement_id IS NULL AND created_at <= $3`, stmtID, partnerID, now); err != nil {
		return false, err
	}
	if status == "posted" {
		if err := postStatementTx(ctx, tx, stmtID, partnerID, settle, period, now, nil); err != nil {
			return false, err
		}
	}
	return true, tx.Commit(ctx)
}

func lockPartnerSettlementRows(ctx context.Context, tx pgx.Tx, partnerID int64, cutoff, now time.Time) error {
	rows, err := tx.Query(ctx, `
		SELECT id FROM partner_commissions
		WHERE partner_id=$1 AND status='pending' AND earned_at < $2
		ORDER BY id FOR UPDATE`, partnerID, cutoff)
	if err != nil {
		return err
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	rows, err = tx.Query(ctx, `
		SELECT id FROM partner_adjustments
		WHERE partner_id=$1 AND statement_id IS NULL AND created_at <= $2
		ORDER BY id FOR UPDATE`, partnerID, now)
	if err != nil {
		return err
	}
	rows.Close()
	return rows.Err()
}

func postStatementTx(ctx context.Context, tx pgx.Tx, stmtID, partnerID, settleCents int64, period, now time.Time, adminID *int64) error {
	var balance string
	if err := tx.QueryRow(ctx, `
		INSERT INTO partner_balances (partner_id, balance, updated_at) VALUES ($1,$2::numeric,$3)
		ON CONFLICT (partner_id) DO UPDATE SET balance = partner_balances.balance + EXCLUDED.balance, updated_at = EXCLUDED.updated_at
		RETURNING balance::text`, partnerID, centsStr(settleCents), now).Scan(&balance); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO partner_balance_transactions (partner_id, amount, balance_after, statement_id, remark, created_at)
		VALUES ($1,$2::numeric,$3::numeric,$4,$5,$6)`,
		partnerID, centsStr(settleCents), balance, stmtID, period.Format("2006-01")+" 对账单入账", now); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE partner_statements SET status='posted', posted_at=$1, posted_by=$2 WHERE id=$3`, now, adminID, stmtID)
	return err
}

// ApproveStatement posts a statement that waits for an administrator.
func (s *PartnerService) ApproveStatement(ctx context.Context, publicID string, adminID int64) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var id, partnerID int64
	var status string
	var settle int64
	var period time.Time
	err = tx.QueryRow(ctx, `SELECT id, partner_id, status, ROUND(settle_amount*100)::bigint, period FROM partner_statements WHERE public_id=$1 FOR UPDATE`, publicID).
		Scan(&id, &partnerID, &status, &settle, &period)
	if errors.Is(err, pgx.ErrNoRows) {
		return partnerErr("对账单不存在")
	}
	if err != nil {
		return err
	}
	if status != "pending_approval" {
		return partnerErr("该对账单不是待确认状态")
	}
	p, err := loadPartner(ctx, tx, partnerID, true)
	if err != nil {
		return err
	}
	if p.StopType != nil && *p.StopType == PartnerStopViolation {
		if _, err := tx.Exec(ctx, `UPDATE partner_statements SET status='withheld' WHERE id=$1`, id); err != nil {
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		return partnerErr("代理已被违规停用，对账单不入账")
	}
	var admin *int64
	if adminID > 0 {
		admin = &adminID
	}
	if err := postStatementTx(ctx, tx, id, partnerID, settle, period, s.now().UTC(), admin); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
