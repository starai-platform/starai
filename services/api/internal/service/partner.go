package service

// 代理分成（两级渠道代理）。代码中用 partner 指代“代理”，agent 已用于 AI 智能体。
// 行为约定见 openspec/changes/add-partner-program。

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/starai/api/internal/util"
)

// PartnerUserError is a validation or rule error whose message can be shown to the user.
type PartnerUserError struct{ Msg string }

func (e *PartnerUserError) Error() string { return e.Msg }

func partnerErr(format string, args ...interface{}) error {
	return &PartnerUserError{Msg: fmt.Sprintf(format, args...)}
}

var (
	ErrPartnerNotFound  = errors.New("代理不存在")
	ErrPartnerForbidden = errors.New("无权查看或操作该代理")
	ErrNotPartner       = errors.New("当前账号没有代理身份")
)

const (
	PartnerStopNormal    = "normal"
	PartnerStopViolation = "violation"
)

// PartnerService owns partner identities, codes, attribution, commissions and settlement.
type PartnerService struct {
	db  *pgxpool.Pool
	now func() time.Time
}

func NewPartnerService(db *pgxpool.Pool) *PartnerService {
	return &PartnerService{db: db, now: func() time.Time { return time.Now().UTC() }}
}

type partnerRow struct {
	ID       int64
	PublicID string
	Level    int
	ParentID *int64
	UserID   *int64
	Name     string
	RateBP   int
	Status   string
	StopType *string
}

func (p *partnerRow) active() bool { return p.Status == "active" }

const partnerCols = `id, public_id, level, parent_id, user_id, name, rate_bp, status, stop_type`

type partnerQueryer interface {
	QueryRow(ctx context.Context, sql string, args ...interface{}) pgx.Row
}

func scanPartner(row pgx.Row) (*partnerRow, error) {
	p := &partnerRow{}
	if err := row.Scan(&p.ID, &p.PublicID, &p.Level, &p.ParentID, &p.UserID, &p.Name, &p.RateBP, &p.Status, &p.StopType); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrPartnerNotFound
		}
		return nil, err
	}
	return p, nil
}

func loadPartner(ctx context.Context, q partnerQueryer, id int64, lock bool) (*partnerRow, error) {
	sql := `SELECT ` + partnerCols + ` FROM partners WHERE id=$1`
	if lock {
		sql += ` FOR UPDATE`
	}
	return scanPartner(q.QueryRow(ctx, sql, id))
}

func (s *PartnerService) partnerByPublicID(ctx context.Context, publicID string) (*partnerRow, error) {
	return scanPartner(s.db.QueryRow(ctx, `SELECT `+partnerCols+` FROM partners WHERE public_id=$1`, publicID))
}

// PartnerForUser returns the partner identity bound to the account, or ErrNotPartner.
func (s *PartnerService) partnerForUser(ctx context.Context, userID int64) (*partnerRow, error) {
	p, err := scanPartner(s.db.QueryRow(ctx, `SELECT `+partnerCols+` FROM partners WHERE user_id=$1`, userID))
	if errors.Is(err, ErrPartnerNotFound) {
		return nil, ErrNotPartner
	}
	return p, err
}

// canView reports whether actor may see target: itself, or a level-2 partner under it.
func canView(actor, target *partnerRow) bool {
	if actor.ID == target.ID {
		return true
	}
	return actor.Level == 1 && target.ParentID != nil && *target.ParentID == actor.ID
}

// ---- settings ----

type PartnerSettings struct {
	DefaultRateBP             int  `json:"default_rate_bp"`
	SettlementDay             int  `json:"settlement_day"`
	StatementRequiresApproval bool `json:"statement_requires_approval"`
}

func (s *PartnerService) Settings(ctx context.Context) (PartnerSettings, error) {
	out := PartnerSettings{DefaultRateBP: 3000, SettlementDay: 1}
	rows, err := s.db.Query(ctx, `SELECT key, value::text FROM system_configs
		WHERE key IN ('partner_default_rate_bp','partner_settlement_day','partner_statement_requires_approval')`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var key, raw string
		if err := rows.Scan(&key, &raw); err != nil {
			return out, err
		}
		raw = strings.Trim(strings.TrimSpace(raw), `"`)
		switch key {
		case "partner_default_rate_bp":
			fmt.Sscanf(raw, "%d", &out.DefaultRateBP)
		case "partner_settlement_day":
			fmt.Sscanf(raw, "%d", &out.SettlementDay)
		case "partner_statement_requires_approval":
			out.StatementRequiresApproval = raw == "true"
		}
	}
	return out, rows.Err()
}

func (s *PartnerService) UpdateSettings(ctx context.Context, in PartnerSettings) (PartnerSettings, error) {
	if in.SettlementDay < 1 || in.SettlementDay > 28 {
		return in, partnerErr("结算日只能设为 1～28 号")
	}
	if in.DefaultRateBP < 0 || in.DefaultRateBP > 10000 {
		return in, partnerErr("默认比例必须在 0%%～100%% 之间")
	}
	approval := "false"
	if in.StatementRequiresApproval {
		approval = "true"
	}
	_, err := s.db.Exec(ctx, `
		INSERT INTO system_configs (key, value, updated_at) VALUES
		  ('partner_default_rate_bp', to_jsonb($1::int), now()),
		  ('partner_settlement_day', to_jsonb($2::int), now()),
		  ('partner_statement_requires_approval', $3::jsonb, now())
		ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value, updated_at=now()`,
		in.DefaultRateBP, in.SettlementDay, approval)
	return in, err
}

// ---- identities ----

func validRateBP(bp int) error {
	if bp < 0 || bp > 10000 {
		return partnerErr("比例必须在 0%%～100%% 之间")
	}
	return nil
}

func isUniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return constraint == "" || pgErr.ConstraintName == constraint
	}
	return false
}

// accountHasPartner reports whether the account has ever been bound to a partner identity.
func accountHasPartner(ctx context.Context, q partnerQueryer, userID int64) (bool, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT count(*) FROM partners WHERE user_id=$1`, userID).Scan(&n)
	return n > 0, err
}

// CreateTopPartner opens a level-1 partner on an existing active account.
func (s *PartnerService) CreateTopPartner(ctx context.Context, userPublicID, name string, rateBP int) (*PartnerDTO, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 64 {
		return nil, partnerErr("代理名称不能为空，且不超过 64 个字")
	}
	if err := validRateBP(rateBP); err != nil {
		return nil, err
	}
	var userID int64
	var status string
	err := s.db.QueryRow(ctx, `SELECT id, status FROM users WHERE public_id=$1`, strings.TrimSpace(userPublicID)).Scan(&userID, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, partnerErr("用户不存在")
	}
	if err != nil {
		return nil, err
	}
	if status != "active" {
		return nil, partnerErr("该用户账号不是正常状态，不能开通代理")
	}
	if has, err := accountHasPartner(ctx, s.db, userID); err != nil {
		return nil, err
	} else if has {
		return nil, partnerErr("该账号已经绑定过代理身份，不能再开通")
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO partners (public_id, level, user_id, name, rate_bp) VALUES ($1,1,$2,$3,$4) RETURNING id`,
		util.NewPublicID("ptn"), userID, name, rateBP).Scan(&id)
	if isUniqueViolation(err, "") {
		return nil, partnerErr("该账号已经绑定过代理身份，不能再开通")
	}
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO partner_balances (partner_id) VALUES ($1)`, id); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.partnerDTO(ctx, id, true)
}

// CreateSubPartner creates a level-2 partner under an active level-1 partner. The new
// partner has no account until someone accepts its invite.
func (s *PartnerService) CreateSubPartner(ctx context.Context, parentID int64, name string, rateBP int) (*PartnerDTO, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 64 {
		return nil, partnerErr("名称不能为空，且不超过 64 个字")
	}
	if err := validRateBP(rateBP); err != nil {
		return nil, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	parent, err := loadPartner(ctx, tx, parentID, true)
	if err != nil {
		return nil, err
	}
	if parent.Level != 1 {
		return nil, partnerErr("二级代理不能再发展下级代理")
	}
	if !parent.active() {
		return nil, partnerErr("代理已停用，不能创建二级代理")
	}
	if rateBP > parent.RateBP {
		return nil, partnerErr("二级代理的比例不能超过 %s", formatRateBP(parent.RateBP))
	}
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO partners (public_id, level, parent_id, name, rate_bp) VALUES ($1,2,$2,$3,$4) RETURNING id`,
		util.NewPublicID("ptn"), parent.ID, name, rateBP).Scan(&id); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO partner_balances (partner_id) VALUES ($1)`, id); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.partnerDTO(ctx, id, true)
}

func formatRateBP(bp int) string {
	return strings.TrimSuffix(strings.TrimSuffix(fmt.Sprintf("%.2f", float64(bp)/100), "0"), ".0") + "%"
}

// UpdateRate changes a partner's rate. A level-2 rate may not exceed its parent's. When a
// level-1 rate drops below some level-2 rates, those are lowered to it and the level-1
// partner is notified. Only future orders use the new rates.
func (s *PartnerService) UpdateRate(ctx context.Context, partnerID int64, rateBP int, actorKind string, actorID int64) (*PartnerDTO, error) {
	if err := validRateBP(rateBP); err != nil {
		return nil, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	p, err := loadPartner(ctx, tx, partnerID, true)
	if err != nil {
		return nil, err
	}
	if !p.active() {
		return nil, partnerErr("代理已停用，不能修改比例")
	}
	if p.Level == 2 {
		parent, err := loadPartner(ctx, tx, *p.ParentID, false)
		if err != nil {
			return nil, err
		}
		if rateBP > parent.RateBP {
			return nil, partnerErr("二级代理的比例不能超过 %s", formatRateBP(parent.RateBP))
		}
	}
	if rateBP == p.RateBP {
		if err := tx.Commit(ctx); err != nil {
			return nil, err
		}
		return s.partnerDTO(ctx, p.ID, true)
	}
	if err := setRateTx(ctx, tx, p.ID, p.RateBP, rateBP, actorKind, actorID); err != nil {
		return nil, err
	}
	if p.Level == 1 && rateBP < p.RateBP {
		rows, err := tx.Query(ctx, `SELECT id, name, rate_bp FROM partners WHERE parent_id=$1 AND status='active' AND rate_bp > $2 FOR UPDATE`, p.ID, rateBP)
		if err != nil {
			return nil, err
		}
		type child struct {
			id   int64
			name string
			bp   int
		}
		var lowered []child
		for rows.Next() {
			var c child
			if err := rows.Scan(&c.id, &c.name, &c.bp); err != nil {
				rows.Close()
				return nil, err
			}
			lowered = append(lowered, c)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		names := make([]string, 0, len(lowered))
		for _, c := range lowered {
			if err := setRateTx(ctx, tx, c.id, c.bp, rateBP, "system", 0); err != nil {
				return nil, err
			}
			names = append(names, c.name)
		}
		if len(lowered) > 0 && p.UserID != nil {
			content := fmt.Sprintf("你的分成比例已调整为 %s。以下二级代理的比例高于新比例，已自动调整为 %s：%s。",
				formatRateBP(rateBP), formatRateBP(rateBP), strings.Join(names, "、"))
			if _, err := tx.Exec(ctx, `INSERT INTO notifications (user_id, title, content, type) VALUES ($1,$2,$3,'system')`,
				*p.UserID, "二级代理比例已自动调整", content); err != nil {
				return nil, err
			}
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.partnerDTO(ctx, p.ID, true)
}

func setRateTx(ctx context.Context, tx pgx.Tx, partnerID int64, oldBP, newBP int, actorKind string, actorID int64) error {
	if _, err := tx.Exec(ctx, `UPDATE partners SET rate_bp=$1, updated_at=now() WHERE id=$2`, newBP, partnerID); err != nil {
		return err
	}
	var actor interface{}
	if actorID > 0 {
		actor = actorID
	}
	_, err := tx.Exec(ctx, `INSERT INTO partner_rate_changes (partner_id, old_bp, new_bp, actor_kind, actor_id) VALUES ($1,$2,$3,$4,$5)`,
		partnerID, oldBP, newBP, actorKind, actor)
	return err
}

// StopPartner stops a partner: its codes stop working and its invites are revoked. A
// violation stop also cancels its unsettled commissions. Stopping a level-1 partner stops
// its level-2 partners with the same type. A level-1 violation stop also upgrades any
// already-stopped level-2 children (e.g. previously normal-stopped) to violation and
// cancels their pending commissions (BUG-02).
func (s *PartnerService) StopPartner(ctx context.Context, partnerID int64, stopType string) error {
	if stopType != PartnerStopNormal && stopType != PartnerStopViolation {
		return partnerErr("停用类型只能是正常停用或违规停用")
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	p, err := loadPartner(ctx, tx, partnerID, true)
	if err != nil {
		return err
	}
	if !p.active() {
		return partnerErr("代理已经停用")
	}
	ids := []int64{p.ID}
	if p.Level == 1 {
		// Normal stop only cascades still-active children. Violation must also cover
		// children that were already stopped, otherwise their pending commissions and
		// balance stay unfrozen.
		childSQL := `SELECT id FROM partners WHERE parent_id=$1 AND status='active' ORDER BY id FOR UPDATE`
		if stopType == PartnerStopViolation {
			childSQL = `SELECT id FROM partners WHERE parent_id=$1 ORDER BY id FOR UPDATE`
		}
		rows, err := tx.Query(ctx, childSQL, p.ID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE partners SET status='stopped', stop_type=$1, stopped_at=now(), updated_at=now() WHERE id = ANY($2)`, stopType, ids); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE partner_codes SET status='disabled' WHERE partner_id = ANY($1) AND status='active'`, ids); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE partner_invites SET status='revoked' WHERE partner_id = ANY($1) AND status='active'`, ids); err != nil {
		return err
	}
	if stopType == PartnerStopViolation {
		if _, err := tx.Exec(ctx, `UPDATE partner_commissions SET status='cancelled' WHERE partner_id = ANY($1) AND status='pending'`, ids); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// ---- codes ----

var (
	partnerCodeRe   = regexp.MustCompile(`^[A-Z0-9]{4,16}$`)
	partnerLetterRe = regexp.MustCompile(`[A-Z]`)
	referralCodeRe  = regexp.MustCompile(`^[0-9]{6}$`)
)

// NormalizePartnerCode trims and upper-cases code and reports whether it has the partner
// code format: 4 to 16 letters and digits with at least one letter.
func NormalizePartnerCode(code string) (string, bool) {
	c := strings.ToUpper(strings.TrimSpace(code))
	return c, partnerCodeRe.MatchString(c) && partnerLetterRe.MatchString(c)
}

const partnerCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"

func randomPartnerCode() (string, error) {
	b := make([]byte, 8)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(partnerCodeAlphabet))))
		if err != nil {
			return "", err
		}
		b[i] = partnerCodeAlphabet[n.Int64()]
	}
	b[0] = partnerCodeAlphabet[int(b[0])%24] // always start with a letter
	return string(b), nil
}

// CreateCode adds a code to an active partner. An empty code gets a random one.
func (s *PartnerService) CreateCode(ctx context.Context, partnerID int64, code, label string) (*PartnerCodeDTO, error) {
	label = strings.TrimSpace(label)
	if len([]rune(label)) > 64 {
		return nil, partnerErr("渠道标签不超过 64 个字")
	}
	p, err := loadPartner(ctx, s.db, partnerID, false)
	if err != nil {
		return nil, err
	}
	if !p.active() {
		return nil, partnerErr("代理已停用，不能创建推广码")
	}
	generated := strings.TrimSpace(code) == ""
	for attempt := 0; attempt < 5; attempt++ {
		c := code
		if generated {
			if c, err = randomPartnerCode(); err != nil {
				return nil, err
			}
		}
		norm, ok := NormalizePartnerCode(c)
		if !ok {
			return nil, partnerErr("推广码必须是 4～16 位字母或数字，且至少包含一个字母")
		}
		var id int64
		err = s.db.QueryRow(ctx, `INSERT INTO partner_codes (partner_id, code, label) VALUES ($1,$2,$3) RETURNING id`, p.ID, norm, label).Scan(&id)
		if isUniqueViolation(err, "partner_codes_code_key") {
			if generated {
				continue
			}
			return nil, partnerErr("推广码 %s 已被使用", norm)
		}
		if err != nil {
			return nil, err
		}
		return s.codeDTO(ctx, id)
	}
	return nil, errors.New("生成推广码失败，请重试")
}

func (s *PartnerService) codeForPartner(ctx context.Context, partnerID, codeID int64) error {
	var owner int64
	err := s.db.QueryRow(ctx, `SELECT partner_id FROM partner_codes WHERE id=$1`, codeID).Scan(&owner)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && owner != partnerID) {
		return partnerErr("推广码不存在")
	}
	return err
}

func (s *PartnerService) UpdateCodeLabel(ctx context.Context, partnerID, codeID int64, label string) error {
	label = strings.TrimSpace(label)
	if len([]rune(label)) > 64 {
		return partnerErr("渠道标签不超过 64 个字")
	}
	if err := s.codeForPartner(ctx, partnerID, codeID); err != nil {
		return err
	}
	_, err := s.db.Exec(ctx, `UPDATE partner_codes SET label=$1 WHERE id=$2`, label, codeID)
	return err
}

func (s *PartnerService) DisableCode(ctx context.Context, partnerID, codeID int64) error {
	if err := s.codeForPartner(ctx, partnerID, codeID); err != nil {
		return err
	}
	_, err := s.db.Exec(ctx, `UPDATE partner_codes SET status='disabled' WHERE id=$1`, codeID)
	return err
}

// ---- invites ----

func hashInviteToken(token string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(token)))
	return hex.EncodeToString(sum[:])
}

// CreateInvite issues a one-time invite for an unbound level-2 partner. Earlier invites
// stop working.
func (s *PartnerService) CreateInvite(ctx context.Context, partnerID int64) (string, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	p, err := loadPartner(ctx, tx, partnerID, true)
	if err != nil {
		return "", err
	}
	if p.Level != 2 {
		return "", partnerErr("只有二级代理需要绑定邀请")
	}
	if !p.active() {
		return "", partnerErr("代理已停用")
	}
	if p.UserID != nil {
		return "", partnerErr("该二级代理已经绑定了账号")
	}
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := hex.EncodeToString(raw)
	if _, err := tx.Exec(ctx, `UPDATE partner_invites SET status='revoked' WHERE partner_id=$1 AND status='active'`, p.ID); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO partner_invites (partner_id, token_hash) VALUES ($1,$2)`, p.ID, hashInviteToken(token)); err != nil {
		return "", err
	}
	return token, tx.Commit(ctx)
}

// InviteInfo describes an invite before the user accepts it.
type InviteInfo struct {
	PartnerName string  `json:"partner_name"`
	ParentName  string  `json:"parent_name"`
	RatePercent float64 `json:"rate_percent"`
}

var errInviteInvalid = &PartnerUserError{Msg: "邀请链接无效或已失效"}

func (s *PartnerService) inviteTx(ctx context.Context, q partnerQueryer, token string, lock bool) (int64, *partnerRow, error) {
	sql := `SELECT id, partner_id FROM partner_invites WHERE token_hash=$1 AND status='active'`
	if lock {
		sql += ` FOR UPDATE`
	}
	var inviteID, partnerID int64
	if err := q.QueryRow(ctx, sql, hashInviteToken(token)).Scan(&inviteID, &partnerID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, nil, errInviteInvalid
		}
		return 0, nil, err
	}
	p, err := loadPartner(ctx, q, partnerID, lock)
	if err != nil {
		return 0, nil, err
	}
	if !p.active() || p.UserID != nil {
		return 0, nil, errInviteInvalid
	}
	return inviteID, p, nil
}

func (s *PartnerService) DescribeInvite(ctx context.Context, token string) (*InviteInfo, error) {
	_, p, err := s.inviteTx(ctx, s.db, token, false)
	if err != nil {
		return nil, err
	}
	info := &InviteInfo{PartnerName: p.Name, RatePercent: float64(p.RateBP) / 100}
	_ = s.db.QueryRow(ctx, `SELECT name FROM partners WHERE id=$1`, *p.ParentID).Scan(&info.ParentName)
	return info, nil
}

// AcceptInvite binds the invite's level-2 partner to the account.
func (s *PartnerService) AcceptInvite(ctx context.Context, userID int64, token string) (*PartnerDTO, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	inviteID, p, err := s.inviteTx(ctx, tx, token, true)
	if err != nil {
		return nil, err
	}
	if has, err := accountHasPartner(ctx, tx, userID); err != nil {
		return nil, err
	} else if has {
		return nil, partnerErr("该账号已经绑定过代理身份，不能再绑定")
	}
	var attributedTo int64
	err = tx.QueryRow(ctx, `SELECT partner_id FROM partner_attributions WHERE user_id=$1`, userID).Scan(&attributedTo)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if attributedTo == p.ID {
		return nil, partnerErr("不能绑定通过该代理推广码注册的账号")
	}
	if _, err := tx.Exec(ctx, `UPDATE partners SET user_id=$1, updated_at=now() WHERE id=$2`, userID, p.ID); err != nil {
		if isUniqueViolation(err, "") {
			return nil, partnerErr("该账号已经绑定过代理身份，不能再绑定")
		}
		return nil, err
	}
	if _, err := tx.Exec(ctx, `UPDATE partner_invites SET status='used', used_by=$1, used_at=now() WHERE id=$2`, userID, inviteID); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.partnerDTO(ctx, p.ID, true)
}
