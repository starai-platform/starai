package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type clientIPKey struct{}

// WithClientIP stores the request's client IP for services that record it.
func WithClientIP(ctx context.Context, ip string) context.Context {
	return context.WithValue(ctx, clientIPKey{}, strings.TrimSpace(ip))
}

func clientIPFrom(ctx context.Context) string {
	ip, _ := ctx.Value(clientIPKey{}).(string)
	if len(ip) > 64 {
		ip = ip[:64]
	}
	return ip
}

// SignupCode is the result of reading the code typed or carried at sign-up: either an
// ordinary referrer (6 digits) or a partner code, never both.
type SignupCode struct {
	ReferrerID *int64
	PartnerID  int64
	CodeID     int64
}

var ErrInvalidReferralCode = errors.New("推荐码无效")

// ResolveSignupCode reads a sign-up code. Six digits keep the existing referral rules; a
// partner code must belong to an active code of an active partner. Anything else is
// rejected the same way an unknown referral code is.
func (s *AuthService) ResolveSignupCode(ctx context.Context, raw string) (*SignupCode, error) {
	code := strings.TrimSpace(raw)
	if code == "" {
		return &SignupCode{}, nil
	}
	if referralCodeRe.MatchString(code) {
		id, err := s.ResolveReferrer(ctx, code)
		if err != nil {
			return nil, err
		}
		return &SignupCode{ReferrerID: id}, nil
	}
	norm, ok := NormalizePartnerCode(code)
	if !ok {
		return nil, ErrInvalidReferralCode
	}
	sc, err := lookupPartnerCode(ctx, s.db, norm)
	if err != nil {
		return nil, err
	}
	return sc, nil
}

func lookupPartnerCode(ctx context.Context, q partnerQueryer, code string) (*SignupCode, error) {
	sc := &SignupCode{}
	err := q.QueryRow(ctx, `
		SELECT c.id, c.partner_id FROM partner_codes c JOIN partners p ON p.id = c.partner_id
		WHERE c.code=$1 AND c.status='active' AND p.status='active'`, code).Scan(&sc.CodeID, &sc.PartnerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrInvalidReferralCode
	}
	return sc, err
}

// partnerFlagThreshold: more than this many sign-ups through one code from one IP within
// 24 hours are flagged for review.
const partnerFlagThreshold = 3

// attachPartnerTx records the user's partner attribution inside the transaction that
// creates the user (or backfills it), and flags bursts from one IP.
func attachPartnerTx(ctx context.Context, tx pgx.Tx, userID int64, sc *SignupCode, source string) error {
	if sc == nil || sc.PartnerID == 0 {
		return nil
	}
	ip := clientIPFrom(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO partner_attributions (user_id, partner_id, code_id, source, signup_ip) VALUES ($1,$2,$3,$4,$5)`,
		userID, sc.PartnerID, sc.CodeID, source, ip); err != nil {
		return err
	}
	if ip == "" {
		return nil
	}
	_, err := tx.Exec(ctx, `
		UPDATE partner_attributions SET flagged=true
		WHERE code_id=$1 AND signup_ip=$2 AND created_at > now() - interval '24 hours'
		  AND (SELECT count(*) FROM partner_attributions WHERE code_id=$1 AND signup_ip=$2 AND created_at > now() - interval '24 hours') > $3`,
		sc.CodeID, ip, partnerFlagThreshold)
	return err
}

// BackfillStatus tells whether the user may still enter a partner code after signing up.
type BackfillStatus struct {
	Eligible bool       `json:"eligible"`
	Deadline *time.Time `json:"deadline,omitempty"`
}

const backfillWindow = 24 * time.Hour

func (s *PartnerService) backfillCheck(ctx context.Context, q partnerQueryer, userID int64) (time.Time, error) {
	var created time.Time
	var hasReferrer, attributed, paid, isPartner bool
	err := q.QueryRow(ctx, `
		SELECT u.created_at, u.referrer_id IS NOT NULL,
		       EXISTS (SELECT 1 FROM partner_attributions WHERE user_id=u.id),
		       EXISTS (SELECT 1 FROM orders WHERE user_id=u.id AND status='paid'),
		       EXISTS (SELECT 1 FROM partners WHERE user_id=u.id)
		FROM users u WHERE u.id=$1`, userID).Scan(&created, &hasReferrer, &attributed, &paid, &isPartner)
	if err != nil {
		return created, err
	}
	deadline := created.Add(backfillWindow)
	switch {
	case attributed:
		return deadline, partnerErr("你已经填写过推广码")
	case hasReferrer:
		return deadline, partnerErr("你注册时已填写推荐码，不能再填写推广码")
	case isPartner:
		return deadline, partnerErr("代理账号不能填写推广码")
	case paid:
		return deadline, partnerErr("只能在首次付费前填写推广码")
	case !s.now().Before(deadline):
		return deadline, partnerErr("只能在注册后 24 小时内填写推广码")
	}
	return deadline, nil
}

func (s *PartnerService) BackfillStatus(ctx context.Context, userID int64) (*BackfillStatus, error) {
	deadline, err := s.backfillCheck(ctx, s.db, userID)
	var ue *PartnerUserError
	if errors.As(err, &ue) {
		return &BackfillStatus{}, nil
	}
	if err != nil {
		return nil, err
	}
	return &BackfillStatus{Eligible: true, Deadline: &deadline}, nil
}

// Backfill attributes a new user to a partner code once, within 24 hours of signing up and
// before the first payment. Ordinary 6-digit referral codes cannot be backfilled.
func (s *PartnerService) Backfill(ctx context.Context, userID int64, raw string) error {
	norm, ok := NormalizePartnerCode(raw)
	if !ok {
		return partnerErr("推广码无效")
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT 1 FROM users WHERE id=$1 FOR UPDATE`, userID); err != nil {
		return err
	}
	if _, err := s.backfillCheck(ctx, tx, userID); err != nil {
		return err
	}
	sc, err := lookupPartnerCode(ctx, tx, norm)
	if errors.Is(err, ErrInvalidReferralCode) {
		return partnerErr("推广码无效")
	}
	if err != nil {
		return err
	}
	if err := attachPartnerTx(ctx, tx, userID, sc, "backfill"); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
