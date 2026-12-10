package billing

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrInsufficientBalance = errors.New("insufficient balance")
	ErrFreezeNotFound      = errors.New("freeze not found")
	ErrInvalidAmount       = errors.New("amount must be finite")
)

const InsufficientBalanceMsg = "账户余额不足"

type Service struct {
	db *pgxpool.Pool
}

func New(db *pgxpool.Pool) *Service {
	return &Service{db: db}
}

func (s *Service) GetWallet(ctx context.Context, userID int64) (compute, frozen float64, err error) {
	err = s.db.QueryRow(ctx,
		`SELECT compute_balance, frozen_compute FROM wallets WHERE user_id=$1`, userID,
	).Scan(&compute, &frozen)
	return
}

func (s *Service) EnsureWallet(ctx context.Context, userID int64) error {
	_, err := s.db.Exec(ctx,
		`INSERT INTO wallets (user_id) VALUES ($1) ON CONFLICT DO NOTHING`, userID)
	return err
}

func (s *Service) Freeze(ctx context.Context, userID int64, amount float64, refType, refID string) error {
	return s.FreezeWithFinalize(ctx, userID, amount, refType, refID, nil)
}

func (s *Service) FreezeWithFinalize(ctx context.Context, userID int64, amount float64, refType, refID string, finalize func(pgx.Tx) error) error {
	if err := requireFiniteAmounts(amount); err != nil {
		return err
	}
	if amount > 0 {
		// The compute ledger stores six decimals; every positive reservation must survive storage.
		amount = math.Ceil(amount*1_000_000) / 1_000_000
		if err := requireFiniteAmounts(amount); err != nil {
			return err
		}
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if amount > 0 {
		// ledger_freeze locks the wallet, adjusts an existing hold for the same reference,
		// and records which credit lots back the reservation.
		if _, err = tx.Exec(ctx, `SELECT ledger_freeze($1,$2,$3,$4)`, userID, amount, refType, refID); err != nil {
			return mapLedgerError(err)
		}
	} else if finalize == nil {
		return nil
	}
	if finalize != nil {
		if err = finalize(tx); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Service) Charge(ctx context.Context, userID int64, freezeAmount, actualAmount float64, refType, refID, txType, remark string) error {
	return s.ChargeWithFinalize(ctx, userID, freezeAmount, actualAmount, refType, refID, txType, remark, nil)
}

func (s *Service) ChargeWithFinalize(ctx context.Context, userID int64, freezeAmount, actualAmount float64, refType, refID, txType, remark string, finalize func(pgx.Tx) error) error {
	if err := requireFiniteAmounts(actualAmount); err != nil {
		return err
	}
	actualAmount = math.Round(actualAmount*1_000_000) / 1_000_000
	if err := requireFiniteAmounts(actualAmount); err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	_ = freezeAmount // The database lock is authoritative; callers may hold a stale estimate.
	// ledger_settle charges the actual amount against the locked lots, returns any surplus
	// (last-used lot first), takes any overage from other lots or records it as debt,
	// and writes the usage transaction. It returns the amount that was locked.
	var lockedAmount float64
	if err = tx.QueryRow(ctx, `SELECT ledger_settle($1,$2,$3,$4,$5,$6)::float8`,
		userID, actualAmount, refType, refID, txType, remark).Scan(&lockedAmount); err != nil {
		return mapLedgerError(err)
	}
	if lockedAmount <= 0 && actualAmount > 0 {
		if finalize != nil {
			return ErrFreezeNotFound
		}
		var alreadyCharged bool
		if err = tx.QueryRow(ctx, `
			SELECT EXISTS(SELECT 1 FROM wallet_transactions
			WHERE user_id=$1 AND direction='out' AND ref_type=$2 AND ref_id=$3)`,
			userID, refType, refID).Scan(&alreadyCharged); err != nil {
			return err
		}
		if !alreadyCharged {
			return ErrFreezeNotFound
		}
		return nil
	}
	if lockedAmount <= 0 && finalize == nil {
		return nil
	}
	if finalize != nil {
		if err = finalize(tx); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func settlementWalletValues(balance, frozen, lockedAmount, actualAmount float64) (float64, float64) {
	if actualAmount < 0 {
		actualAmount = 0
	}
	newFrozen := frozen - lockedAmount
	if newFrozen < 0 {
		newFrozen = 0
	}
	return balance - actualAmount, newFrozen
}

func (s *Service) Unfreeze(ctx context.Context, userID int64, amount float64, refType, refID string) error {
	return s.UnfreezeWithFinalize(ctx, userID, amount, refType, refID, nil)
}

func (s *Service) UnfreezeWithFinalize(ctx context.Context, userID int64, amount float64, refType, refID string, finalize func(pgx.Tx) error) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	_ = amount // Always release the complete active reservation for this reference.
	var released float64
	if err = tx.QueryRow(ctx, `SELECT ledger_release($1,$2,$3)::float8`, userID, refType, refID).Scan(&released); err != nil {
		return mapLedgerError(err)
	}
	if released <= 0 && finalize == nil {
		return nil
	}
	if finalize != nil {
		if err = finalize(tx); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func sumLockedFreezes(ctx context.Context, tx pgx.Tx, userID int64, refType, refID string) (float64, error) {
	rows, err := tx.Query(ctx,
		`SELECT amount FROM balance_freezes
		 WHERE user_id=$1 AND ref_type=$2 AND ref_id=$3 AND status='frozen'
		 FOR UPDATE`,
		userID, refType, refID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	total := 0.0
	for rows.Next() {
		var amount float64
		if err := rows.Scan(&amount); err != nil {
			return 0, err
		}
		total += amount
		if err := requireFiniteAmounts(amount, total); err != nil {
			return 0, err
		}
	}
	return total, rows.Err()
}

// Credit adds compute credits as a new lot. The lot source and default expiry are derived
// from the transaction type (see CreditSourceForTxType and the credit_lot_expiry_days config).
func (s *Service) Credit(ctx context.Context, userID int64, amount float64, txType, refType, refID, remark string) error {
	return s.CreditWithFinalize(ctx, userID, amount, txType, refType, refID, remark, nil)
}

func (s *Service) CreditWithFinalize(ctx context.Context, userID int64, amount float64, txType, refType, refID, remark string, finalize func(pgx.Tx) error) error {
	_, err := s.GrantWithFinalize(ctx, GrantInput{
		UserID:  userID,
		Amount:  amount,
		Source:  CreditSourceForTxType(txType),
		TxType:  txType,
		RefType: refType,
		RefID:   refID,
		Remark:  remark,
	}, finalize)
	return err
}

// Grant adds a credit lot. When ExpiresAt is nil and UseDefaultExpiry is true, the
// configured default for the source applies. A non-empty GrantKey makes the grant idempotent.
func (s *Service) Grant(ctx context.Context, input GrantInput) (GrantResult, error) {
	return s.GrantWithFinalize(ctx, input, nil)
}

func (s *Service) GrantWithFinalize(ctx context.Context, input GrantInput, finalize func(pgx.Tx) error) (GrantResult, error) {
	if err := requireFiniteAmounts(input.Amount); err != nil {
		return GrantResult{}, err
	}
	if input.Amount <= 0 {
		return GrantResult{}, errors.New("credit amount must be positive")
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return GrantResult{}, err
	}
	defer tx.Rollback(ctx)
	result, err := GrantTx(ctx, tx, input)
	if err != nil {
		return GrantResult{}, err
	}
	if finalize != nil {
		if err = finalize(tx); err != nil {
			return GrantResult{}, err
		}
	}
	return result, tx.Commit(ctx)
}

func (s *Service) CreditCash(ctx context.Context, userID int64, amount float64, txType, refType, refID, remark string) error {
	if err := requireFiniteAmounts(amount); err != nil {
		return err
	}
	if amount <= 0 {
		return errors.New("cash credit amount must be positive")
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var balance float64
	err = tx.QueryRow(ctx, `SELECT cash_balance FROM wallets WHERE user_id=$1 FOR UPDATE`, userID).Scan(&balance)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			_, err = tx.Exec(ctx, `INSERT INTO wallets (user_id, cash_balance) VALUES ($1, $2)`, userID, amount)
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx,
				`INSERT INTO cash_transactions (user_id, type, direction, amount, balance_after, ref_type, ref_id, remark)
				 VALUES ($1,$2,'in',$3,$3,$4,$5,$6)`,
				userID, txType, amount, refType, refID, remark)
			if err != nil {
				return err
			}
			return tx.Commit(ctx)
		}
		return err
	}

	newBalance := balance + amount
	if err := requireFiniteAmounts(newBalance); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE wallets SET cash_balance=$1, updated_at=now() WHERE user_id=$2`, newBalance, userID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO cash_transactions (user_id, type, direction, amount, balance_after, ref_type, ref_id, remark)
		 VALUES ($1,$2,'in',$3,$4,$5,$6,$7)`,
		userID, txType, amount, newBalance, refType, refID, remark)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Service) DebitCash(ctx context.Context, userID int64, amount float64, txType, refType, refID, remark string) error {
	if err := requireFiniteAmounts(amount); err != nil {
		return err
	}
	if amount <= 0 {
		return errors.New("cash debit amount must be positive")
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var balance float64
	if err = tx.QueryRow(ctx, `SELECT cash_balance FROM wallets WHERE user_id=$1 FOR UPDATE`, userID).Scan(&balance); err != nil {
		return err
	}
	if balance < amount {
		return ErrInsufficientBalance
	}
	newBalance := balance - amount
	if err := requireFiniteAmounts(newBalance); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE wallets SET cash_balance=$1, updated_at=now() WHERE user_id=$2`, newBalance, userID); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx,
		`INSERT INTO cash_transactions (user_id, type, direction, amount, balance_after, ref_type, ref_id, remark)
		 VALUES ($1,$2,'out',$3,$4,$5,$6,$7)`,
		userID, txType, amount, newBalance, refType, refID, remark); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Service) AwardReferralOnRecharge(ctx context.Context, referredID int64, paidAmount, creditedAmount float64, triggerType, triggerID string) error {
	var referrerID, levelID int64
	var account, rewardType, rewardTrigger string
	var rewardValue float64
	err := s.db.QueryRow(ctx, `
		SELECT u.referrer_id, ml.id, ml.referral_reward_account, ml.referral_reward_amount,
		       COALESCE(ml.referral_reward_type,'fixed'), COALESCE(ml.referral_reward_trigger,'first_recharge')
		FROM users u
		JOIN users r ON r.id = u.referrer_id
		JOIN member_levels ml ON ml.id = r.member_level_id
		WHERE u.id=$1 AND u.referrer_id IS NOT NULL AND ml.is_enabled=true`,
		referredID).Scan(&referrerID, &levelID, &account, &rewardValue, &rewardType, &rewardTrigger)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	if rewardTrigger == "first_recharge" {
		var firstType, firstID string
		if err := s.db.QueryRow(ctx, `
			SELECT ref_type, ref_id FROM wallet_transactions
			WHERE user_id=$1 AND direction='in' AND type IN ('card_recharge','online_recharge')
			ORDER BY created_at ASC, id ASC LIMIT 1`, referredID).Scan(&firstType, &firstID); err != nil {
			return err
		}
		if firstType != triggerType || firstID != triggerID {
			return nil
		}
	}
	if rewardValue <= 0 {
		return nil
	}
	amount := referralRewardAmount(rewardValue, rewardType, account, paidAmount, creditedAmount)
	if err := requireFiniteAmounts(amount); err != nil {
		return err
	}
	if amount <= 0 {
		return nil
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var existing int
	if err = tx.QueryRow(ctx, `SELECT 1 FROM referral_rewards WHERE referred_id=$1 AND trigger_type=$2 AND trigger_id=$3`, referredID, triggerType, triggerID).Scan(&existing); err == nil {
		return nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}

	var balance float64
	if account == "cash" {
		if err = tx.QueryRow(ctx, `SELECT cash_balance FROM wallets WHERE user_id=$1 FOR UPDATE`, referrerID).Scan(&balance); err != nil {
			return err
		}
		newBalance := balance + amount
		if err := requireFiniteAmounts(newBalance); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE wallets SET cash_balance=$1, updated_at=now() WHERE user_id=$2`, newBalance, referrerID); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx,
			`INSERT INTO cash_transactions (user_id, type, direction, amount, balance_after, ref_type, ref_id, remark)
			 VALUES ($1,'referral_reward','in',$2,$3,$4,$5,'推荐奖励')`,
			referrerID, amount, newBalance, triggerType, triggerID); err != nil {
			return err
		}
	} else {
		if _, err = GrantTx(ctx, tx, GrantInput{
			UserID: referrerID, Amount: amount, Source: SourceReferral,
			TxType: "referral_reward", RefType: triggerType, RefID: triggerID, Remark: "推荐奖励",
		}); err != nil {
			return err
		}
		account = "compute"
	}
	if _, err = tx.Exec(ctx, `
		INSERT INTO referral_rewards (referrer_id, referred_id, member_level_id, reward_account, amount, trigger_type, trigger_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		referrerID, referredID, levelID, account, amount, triggerType, triggerID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func referralRewardAmount(rewardValue float64, rewardType, account string, paidAmount, creditedAmount float64) float64 {
	if rewardType != "percent" {
		return rewardValue
	}
	base := creditedAmount
	if account == "cash" && paidAmount > 0 {
		base = paidAmount
	}
	return base * rewardValue / 100
}

func (s *Service) ReconcileReferralRewards(ctx context.Context, limit int) (int, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.Query(ctx, `
		SELECT wt.user_id, COALESCE(o.amount, wt.amount), wt.amount, wt.ref_type, wt.ref_id
		FROM wallet_transactions wt
		JOIN users u ON u.id=wt.user_id AND u.referrer_id IS NOT NULL
		JOIN users r ON r.id=u.referrer_id
		JOIN member_levels ml ON ml.id=r.member_level_id AND ml.is_enabled=true AND ml.referral_reward_amount>0
		LEFT JOIN orders o ON wt.ref_type='order' AND o.order_no=wt.ref_id
		LEFT JOIN referral_rewards rr
		  ON rr.referred_id=wt.user_id AND rr.trigger_type=wt.ref_type AND rr.trigger_id=wt.ref_id
		WHERE wt.direction='in' AND wt.type IN ('card_recharge','online_recharge') AND rr.id IS NULL
		  AND (COALESCE(ml.referral_reward_trigger,'first_recharge')='every_recharge' OR NOT EXISTS (
		    SELECT 1 FROM wallet_transactions prior
		    WHERE prior.user_id=wt.user_id AND prior.direction='in' AND prior.type IN ('card_recharge','online_recharge')
		      AND (prior.created_at < wt.created_at OR (prior.created_at=wt.created_at AND prior.id < wt.id))
		  ))
		ORDER BY wt.created_at ASC, wt.id ASC LIMIT $1`, limit)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	type pendingReward struct {
		userID                 int64
		paid, credited         float64
		triggerType, triggerID string
	}
	pending := make([]pendingReward, 0, limit)
	for rows.Next() {
		var item pendingReward
		if err := rows.Scan(&item.userID, &item.paid, &item.credited, &item.triggerType, &item.triggerID); err != nil {
			return 0, err
		}
		pending = append(pending, item)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	processed := 0
	for _, item := range pending {
		if err := s.AwardReferralOnRecharge(ctx, item.userID, item.paid, item.credited, item.triggerType, item.triggerID); err != nil {
			return processed, err
		}
		processed++
	}
	return processed, nil
}

// CountLedgerMismatches counts users whose ledger does not add up: the wallet balance
// differs from the last transaction, the cash balance differs from the last cash
// transaction, or the wallet totals differ from the credit lots (balance = Σ remaining +
// frozen, frozen = Σ frozen = Σ active reservations).
func (s *Service) CountLedgerMismatches(ctx context.Context) (int, error) {
	var count int
	err := s.db.QueryRow(ctx, `
		SELECT COUNT(*) FROM (
		  SELECT w.user_id
		  FROM wallets w
		  JOIN LATERAL (
		    SELECT balance_after FROM wallet_transactions wt
		    WHERE wt.user_id=w.user_id ORDER BY wt.id DESC LIMIT 1
		  ) latest ON true
		  WHERE ABS(w.compute_balance-latest.balance_after) > 0.000001
		  UNION
		  SELECT w.user_id
		  FROM wallets w
		  JOIN LATERAL (
		    SELECT balance_after FROM cash_transactions ct
		    WHERE ct.user_id=w.user_id ORDER BY ct.id DESC LIMIT 1
		  ) latest ON true
		  WHERE ABS(w.cash_balance-latest.balance_after) > 0.01
		  UNION
		  SELECT w.user_id
		  FROM wallets w
		  LEFT JOIN (
		    SELECT user_id, SUM(remaining+frozen) AS total, SUM(frozen) AS frozen
		    FROM credit_lots GROUP BY user_id
		  ) l ON l.user_id=w.user_id
		  LEFT JOIN (
		    SELECT user_id, SUM(amount) AS frozen FROM balance_freezes WHERE status='frozen' GROUP BY user_id
		  ) f ON f.user_id=w.user_id
		  WHERE ABS(COALESCE(w.compute_balance,0)-COALESCE(l.total,0)) > 0.000001
		     OR ABS(COALESCE(w.frozen_compute,0)-COALESCE(l.frozen,0)) > 0.000001
		     OR ABS(COALESCE(l.frozen,0)-COALESCE(f.frozen,0)) > 0.000001
		) mismatches`).Scan(&count)
	return count, err
}

// AdjustBalance applies an administrator adjustment. Positive amounts without an expiry go
// to the general balance lot; negative amounts are charged directly and may create debt.
func (s *Service) AdjustBalance(ctx context.Context, userID int64, amount float64, remark string) error {
	return s.AdjustBalanceWithExpiry(ctx, userID, amount, remark, nil)
}

// AdjustBalanceWithExpiry is AdjustBalance with an optional expiry for positive amounts.
func (s *Service) AdjustBalanceWithExpiry(ctx context.Context, userID int64, amount float64, remark string, expiresAt *time.Time) error {
	if err := requireFiniteAmounts(amount); err != nil {
		return err
	}
	if amount == 0 {
		return errors.New("adjustment amount must not be zero")
	}
	ref := fmt.Sprintf("%d", userID)
	if amount > 0 {
		if expiresAt != nil && !expiresAt.After(time.Now()) {
			return errors.New("expiry must be in the future")
		}
		_, err := s.Grant(ctx, GrantInput{
			UserID: userID, Amount: amount, Source: SourceAdmin, ExpiresAt: expiresAt, NoExpiry: expiresAt == nil,
			TxType: "admin_adjust", RefType: "admin", RefID: ref, Remark: remark,
		})
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = DebitTx(ctx, tx, userID, -amount, true, "admin_adjust", "admin", ref, remark); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func requireFiniteAmounts(amounts ...float64) error {
	for _, amount := range amounts {
		if math.IsNaN(amount) || math.IsInf(amount, 0) {
			return ErrInvalidAmount
		}
	}
	return nil
}
