package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Credit lot sources. Subscription lots are consumed first, then lots with an expiry
// (earliest first), then lots that never expire.
const (
	SourceSubscription = "subscription"
	SourcePackage      = "package"
	SourceSignupBonus  = "signup_bonus"
	SourceCard         = "card"
	SourceCheckin      = "checkin"
	SourceReferral     = "referral"
	SourceAdmin        = "admin"
	// SourceBalance is the per-user general balance lot: never expires, receives redirected
	// refunds when there is no active subscription, and carries debt as a negative remainder.
	SourceBalance = "balance"
)

const expiryConfigKey = "credit_lot_expiry_days"

// GrantInput describes a credit lot to add.
type GrantInput struct {
	UserID int64
	Amount float64
	Source string
	// ExpiresAt sets an explicit expiry. When nil, NoExpiry decides between the configured
	// default for Source (false) and a lot that never expires (true).
	ExpiresAt *time.Time
	NoExpiry  bool
	// GrantKey makes the grant idempotent: a repeated key returns the first lot.
	GrantKey string
	TxType   string
	RefType  string
	RefID    string
	Remark   string
}

// GrantResult reports the lot that holds the grant and whether this call created it.
type GrantResult struct {
	LotID   int64
	Created bool
}

// CreditLot is a user-visible credit lot.
type CreditLot struct {
	ID        int64      `json:"id"`
	Source    string     `json:"source"`
	Amount    float64    `json:"amount"`
	Remaining float64    `json:"remaining"`
	Frozen    float64    `json:"frozen"`
	ExpiresAt *time.Time `json:"expires_at"`
	Status    string     `json:"status"`
	RefType   string     `json:"ref_type"`
	RefID     string     `json:"ref_id"`
	CreatedAt time.Time  `json:"created_at"`
	ClosedAt  *time.Time `json:"closed_at"`
}

// CreditSourceForTxType maps legacy wallet transaction types to lot sources.
func CreditSourceForTxType(txType string) string {
	switch txType {
	case "online_recharge", "package_recharge":
		return SourcePackage
	case "card_recharge":
		return SourceCard
	case "daily_checkin":
		return SourceCheckin
	case "signup_bonus":
		return SourceSignupBonus
	case "referral_reward":
		return SourceReferral
	case "admin_adjust":
		return SourceAdmin
	case "subscription_grant", "subscription_upgrade":
		return SourceSubscription
	}
	return SourceBalance
}

// DefaultExpiry returns the configured expiry for a source, or nil when lots of that
// source never expire.
func DefaultExpiry(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, source string, now time.Time) (*time.Time, error) {
	var raw []byte
	err := q.QueryRow(ctx, `SELECT value FROM system_configs WHERE key=$1`, expiryConfigKey).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	days := map[string]*float64{}
	if err := json.Unmarshal(raw, &days); err != nil {
		return nil, fmt.Errorf("invalid %s config: %w", expiryConfigKey, err)
	}
	value := days[source]
	if value == nil || *value <= 0 {
		return nil, nil
	}
	expires := now.Add(time.Duration(*value * float64(24*time.Hour)))
	return &expires, nil
}

// GrantTx adds a credit lot inside an existing transaction.
func GrantTx(ctx context.Context, tx pgx.Tx, input GrantInput) (GrantResult, error) {
	if err := requireFiniteAmounts(input.Amount); err != nil {
		return GrantResult{}, err
	}
	if input.Amount <= 0 {
		return GrantResult{}, errors.New("credit amount must be positive")
	}
	source := strings.TrimSpace(input.Source)
	if source == "" {
		source = SourceBalance
	}
	expires := input.ExpiresAt
	if expires == nil && !input.NoExpiry && source != SourceBalance {
		var err error
		if expires, err = DefaultExpiry(ctx, tx, source, time.Now()); err != nil {
			return GrantResult{}, err
		}
	}
	if expires == nil && source == SourceAdmin {
		// Admin credits without an expiry go to the general balance lot.
		source = SourceBalance
	}
	var key *string
	if k := strings.TrimSpace(input.GrantKey); k != "" {
		key = &k
	}
	var result GrantResult
	err := tx.QueryRow(ctx, `SELECT lot_id, created FROM ledger_grant($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
		input.UserID, input.Amount, source, expires, key, input.TxType, input.RefType, input.RefID, input.Remark,
	).Scan(&result.LotID, &result.Created)
	if err != nil {
		return GrantResult{}, mapLedgerError(err)
	}
	return result, nil
}

// DebitTx charges compute directly (without a reservation) inside an existing transaction
// and returns the wallet transaction id. With allowDebt=false, insufficient credit fails.
func DebitTx(ctx context.Context, tx pgx.Tx, userID int64, amount float64, allowDebt bool, txType, refType, refID, remark string) (int64, error) {
	if err := requireFiniteAmounts(amount); err != nil {
		return 0, err
	}
	var id int64
	if err := tx.QueryRow(ctx, `SELECT ledger_debit($1,$2,$3,$4,$5,$6,$7)`,
		userID, amount, allowDebt, txType, refType, refID, remark).Scan(&id); err != nil {
		return 0, mapLedgerError(err)
	}
	return id, nil
}

// VoidLot closes an active lot early (for example when a subscription period ends).
// Locked credits stay with their reservations and are redirected when returned.
func (s *Service) VoidLot(ctx context.Context, lotID int64, remark string) (float64, error) {
	var removed float64
	err := s.db.QueryRow(ctx, `SELECT ledger_close_lot($1,'voided','credit_void',$2)::float8`, lotID, remark).Scan(&removed)
	return removed, mapLedgerError(err)
}

// ExpireDueLots expires up to limit lots whose expiry has passed, one transaction per lot.
func (s *Service) ExpireDueLots(ctx context.Context, limit int) (int, error) {
	return ExpireDueLots(ctx, s.db, limit)
}

// ExpireDueLots is shared with callers that only hold a pool.
func ExpireDueLots(ctx context.Context, db interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}, limit int) (int, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := db.Query(ctx, `
		SELECT id FROM credit_lots
		WHERE status='active' AND expires_at IS NOT NULL AND expires_at <= now()
		ORDER BY expires_at, id LIMIT $1`, limit)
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
	expired := 0
	for _, id := range ids {
		var removed float64
		if err := db.QueryRow(ctx, `SELECT ledger_close_lot($1,'expired','credit_expire','算力过期')::float8`, id).Scan(&removed); err != nil {
			return expired, mapLedgerError(err)
		}
		expired++
	}
	return expired, nil
}

// ListLots returns a user's lots, active ones first.
func (s *Service) ListLots(ctx context.Context, userID int64, includeClosed bool) ([]CreditLot, error) {
	query := `
		SELECT id, source, amount::float8, remaining::float8, frozen::float8, expires_at, status,
		       ref_type, ref_id, created_at, closed_at
		FROM credit_lots WHERE user_id=$1`
	if !includeClosed {
		query += ` AND (status='active' OR frozen > 0)`
	}
	query += ` ORDER BY CASE WHEN status='active' THEN 0 ELSE 1 END,
	           CASE WHEN source='subscription' THEN 0 WHEN expires_at IS NOT NULL THEN 1 ELSE 2 END,
	           expires_at NULLS LAST, id`
	rows, err := s.db.Query(ctx, query, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	lots := []CreditLot{}
	for rows.Next() {
		var lot CreditLot
		if err := rows.Scan(&lot.ID, &lot.Source, &lot.Amount, &lot.Remaining, &lot.Frozen, &lot.ExpiresAt,
			&lot.Status, &lot.RefType, &lot.RefID, &lot.CreatedAt, &lot.ClosedAt); err != nil {
			return nil, err
		}
		lots = append(lots, lot)
	}
	return lots, rows.Err()
}

// CreditSummary groups a user's usable credits for the wallet page.
type CreditSummary struct {
	Available       float64            `json:"available"`
	Debt            float64            `json:"debt"`
	BySource        map[string]float64 `json:"by_source"`
	NextExpiry      *time.Time         `json:"next_expiry"`
	NextExpiryValue float64            `json:"next_expiry_amount"`
	Lots            []CreditLot        `json:"lots"`
}

// Summary returns usable credits grouped by source, the soonest expiry and any debt.
func (s *Service) Summary(ctx context.Context, userID int64) (CreditSummary, error) {
	lots, err := s.ListLots(ctx, userID, false)
	if err != nil {
		return CreditSummary{}, err
	}
	summary := CreditSummary{BySource: map[string]float64{}, Lots: lots}
	now := time.Now()
	for _, lot := range lots {
		if lot.Source == SourceBalance && lot.Remaining < 0 {
			summary.Debt += -lot.Remaining
			continue
		}
		if lot.Status != "active" || lot.Remaining <= 0 || (lot.ExpiresAt != nil && !lot.ExpiresAt.After(now)) {
			continue
		}
		summary.Available += lot.Remaining
		summary.BySource[lot.Source] += lot.Remaining
		if lot.ExpiresAt != nil {
			if summary.NextExpiry == nil || lot.ExpiresAt.Before(*summary.NextExpiry) {
				at := *lot.ExpiresAt
				summary.NextExpiry = &at
				summary.NextExpiryValue = lot.Remaining
			} else if lot.ExpiresAt.Equal(*summary.NextExpiry) {
				summary.NextExpiryValue += lot.Remaining
			}
		}
	}
	summary.Available -= summary.Debt
	return summary, nil
}

func mapLedgerError(err error) error {
	if err == nil {
		return nil
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Message {
		case "INSUFFICIENT_BALANCE":
			return ErrInsufficientBalance
		case "INVALID_AMOUNT":
			return ErrInvalidAmount
		}
		if pgErr.Code == "22003" { // numeric_value_out_of_range: the amount cannot be stored
			return ErrInvalidAmount
		}
	}
	return err
}
