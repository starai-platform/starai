package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// PartnerDTO describes a partner identity. It never carries the parent's rate.
type PartnerDTO struct {
	PublicID       string     `json:"public_id"`
	Level          int        `json:"level"`
	Name           string     `json:"name"`
	RateBP         int        `json:"rate_bp"`
	RatePercent    float64    `json:"rate_percent"`
	Status         string     `json:"status"`
	StopType       *string    `json:"stop_type,omitempty"`
	Bound          bool       `json:"bound"`
	UserPublicID   *string    `json:"user_public_id,omitempty"`
	UserLabel      string     `json:"user_label,omitempty"`
	ParentPublicID *string    `json:"parent_public_id,omitempty"`
	ParentName     *string    `json:"parent_name,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	StoppedAt      *time.Time `json:"stopped_at,omitempty"`
}

type PartnerCodeDTO struct {
	ID        int64     `json:"id"`
	Code      string    `json:"code"`
	Label     string    `json:"label"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
}

// maskEmail keeps the first two characters of the local part and the domain.
func maskEmail(email string) string {
	at := strings.LastIndex(email, "@")
	if at <= 0 {
		return maskText(email)
	}
	local := []rune(email[:at])
	keep := 2
	if len(local) <= 2 {
		keep = 1
	}
	return string(local[:keep]) + "***" + email[at:]
}

func maskText(s string) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) == 0 {
		return "***"
	}
	return string(r[:1]) + "***"
}

// userLabelSQL selects the user's e-mail, or nickname when there is none, for masking.
const userLabelSQL = `COALESCE((SELECT identifier FROM auth_identities ai WHERE ai.user_id=u.id AND ai.provider='email' LIMIT 1), u.nickname, '')`

func maskUserLabel(raw string) string {
	if strings.Contains(raw, "@") {
		return maskEmail(raw)
	}
	return maskText(raw)
}

// partnerDTO loads a partner. unmaskedUser shows the bound account in full (admin views).
func (s *PartnerService) partnerDTO(ctx context.Context, id int64, unmaskedUser bool) (*PartnerDTO, error) {
	d := &PartnerDTO{}
	var userLabel *string
	err := s.db.QueryRow(ctx, `
		SELECT p.public_id, p.level, p.name, p.rate_bp, p.status, p.stop_type, p.created_at, p.stopped_at,
		       u.public_id, CASE WHEN u.id IS NULL THEN NULL ELSE `+userLabelSQL+` END,
		       pp.public_id, pp.name
		FROM partners p
		LEFT JOIN users u ON u.id = p.user_id
		LEFT JOIN partners pp ON pp.id = p.parent_id
		WHERE p.id=$1`, id).Scan(&d.PublicID, &d.Level, &d.Name, &d.RateBP, &d.Status, &d.StopType, &d.CreatedAt, &d.StoppedAt,
		&d.UserPublicID, &userLabel, &d.ParentPublicID, &d.ParentName)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrPartnerNotFound
	}
	if err != nil {
		return nil, err
	}
	d.RatePercent = float64(d.RateBP) / 100
	d.Bound = d.UserPublicID != nil
	if userLabel != nil {
		if unmaskedUser {
			d.UserLabel = *userLabel
		} else {
			d.UserLabel = maskUserLabel(*userLabel)
		}
	}
	return d, nil
}

func (s *PartnerService) codeDTO(ctx context.Context, id int64) (*PartnerCodeDTO, error) {
	d := &PartnerCodeDTO{}
	err := s.db.QueryRow(ctx, `SELECT id, code, label, status, created_at FROM partner_codes WHERE id=$1`, id).
		Scan(&d.ID, &d.Code, &d.Label, &d.Status, &d.CreatedAt)
	return d, err
}

func (s *PartnerService) listCodes(ctx context.Context, partnerID int64) ([]PartnerCodeDTO, error) {
	rows, err := s.db.Query(ctx, `SELECT id, code, label, status, created_at FROM partner_codes WHERE partner_id=$1 ORDER BY id`, partnerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PartnerCodeDTO{}
	for rows.Next() {
		var d PartnerCodeDTO
		if err := rows.Scan(&d.ID, &d.Code, &d.Label, &d.Status, &d.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
