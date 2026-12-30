package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Tier entitlements (tier-entitlements). Limits are configured, resolved at submit time,
// and enforced by the API. The web client only displays them.

const (
	TierCodeFree     = "free"
	TierCodeRecharge = "recharge"

	TierSourceSubscription = "subscription"
	TierSourceRecharge     = "recharge"
	TierSourceFree         = "free"
	TierSourceOverride     = "admin_override"
	TierSourceDisabled     = "disabled"

	QueuePriorityNormal = "normal"
	QueuePriorityHigh   = "high"

	TierErrResolution  = "TIER_RESOLUTION_LIMIT"
	TierErrConcurrency = "TIER_CONCURRENCY_LIMIT"
	TierErrModel       = "TIER_MODEL_LIMIT"

	tierUpgradePath = "/app/plans"

	configTierEnabled  = "tier_entitlements_enabled"
	configTierFree     = "tier_entitlements_free"
	configTierRecharge = "tier_entitlements_recharge"
)

var resolutionRank = map[string]int{
	"480p":  1,
	"720p":  2,
	"1080p": 3,
}

// Entitlements is one tier's limits. AllowedModelCodes empty means every model.
type Entitlements struct {
	MaxResolution     string   `json:"max_resolution"`
	WatermarkRequired bool     `json:"watermark_required"`
	CommercialUse     bool     `json:"commercial_use"`
	MaxConcurrentJobs int      `json:"max_concurrent_jobs"`
	QueuePriority     string   `json:"queue_priority"`
	AllowedModelCodes []string `json:"allowed_model_codes"`
}

// Public matches GET /api/me/entitlements entitlements. Watermark is the API name
// of WatermarkRequired.
func (e Entitlements) Public() map[string]any {
	codes := e.AllowedModelCodes
	if codes == nil {
		codes = []string{}
	}
	return map[string]any{
		"max_resolution":      e.MaxResolution,
		"watermark":           e.WatermarkRequired,
		"commercial_use":      e.CommercialUse,
		"max_concurrent_jobs": e.MaxConcurrentJobs,
		"queue_priority":      e.QueuePriority,
		"allowed_model_codes": codes,
	}
}

// TierSnapshot is stored on the task at submit time.
type TierSnapshot struct {
	TierCode          string        `json:"tier_code"`
	TierSource        string        `json:"tier_source"`
	PlanCode          string        `json:"plan_code,omitempty"`
	PlanName          string        `json:"plan_name,omitempty"`
	MaxResolution     string        `json:"max_resolution"`
	WatermarkRequired bool          `json:"watermark_required"`
	CommercialUse     bool          `json:"commercial_use"`
	MaxConcurrentJobs int           `json:"max_concurrent_jobs"`
	QueuePriority     string        `json:"queue_priority"`
	AllowedModelCodes []string      `json:"allowed_model_codes"`
	ResolvedAt        time.Time     `json:"resolved_at"`
	Override          *TierOverride `json:"override,omitempty"`
}

func (s TierSnapshot) Entitlements() Entitlements {
	return Entitlements{
		MaxResolution:     s.MaxResolution,
		WatermarkRequired: s.WatermarkRequired,
		CommercialUse:     s.CommercialUse,
		MaxConcurrentJobs: s.MaxConcurrentJobs,
		QueuePriority:     s.QueuePriority,
		AllowedModelCodes: append([]string(nil), s.AllowedModelCodes...),
	}
}

// TierOverride is an admin assignment that has not expired.
type TierOverride struct {
	TierCode  string    `json:"tier_code"`
	ExpiresAt time.Time `json:"expires_at"`
	Reason    string    `json:"reason,omitempty"`
}

// EntitlementError is the body returned when a submit is rejected.
type EntitlementError struct {
	Code    string         `json:"error_code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details"`
}

func (e *EntitlementError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

func (e *EntitlementError) HTTPBody() map[string]any {
	details := e.Details
	if details == nil {
		details = map[string]any{}
	}
	return map[string]any{
		"error_code": e.Code,
		"message":    e.Message,
		"details":    details,
	}
}

// DefaultFreeEntitlements is the shipped free tier.
func DefaultFreeEntitlements() Entitlements {
	return Entitlements{
		MaxResolution: "720p", WatermarkRequired: true, CommercialUse: false,
		MaxConcurrentJobs: 1, QueuePriority: QueuePriorityNormal, AllowedModelCodes: []string{},
	}
}

// DefaultRechargeEntitlements is the shipped paid-once tier.
func DefaultRechargeEntitlements() Entitlements {
	return Entitlements{
		MaxResolution: "720p", WatermarkRequired: false, CommercialUse: true,
		MaxConcurrentJobs: 1, QueuePriority: QueuePriorityNormal, AllowedModelCodes: []string{},
	}
}

// UnrestrictedEntitlements is used when the feature flag is off.
func UnrestrictedEntitlements() Entitlements {
	return Entitlements{
		MaxResolution: "1080p", WatermarkRequired: false, CommercialUse: true,
		MaxConcurrentJobs: 100, QueuePriority: QueuePriorityNormal, AllowedModelCodes: []string{},
	}
}

// NormalizeResolution accepts 1080P and 1080p. Unknown values are rejected.
func NormalizeResolution(raw string) (string, bool) {
	value := strings.ToLower(strings.TrimSpace(raw))
	if _, ok := resolutionRank[value]; !ok {
		return "", false
	}
	return value, true
}

// ResolutionExceeds reports whether requested is strictly above limit.
func ResolutionExceeds(requested, limit string) (bool, error) {
	req, ok := NormalizeResolution(requested)
	if !ok {
		return false, fmt.Errorf("未知分辨率：%s", strings.TrimSpace(requested))
	}
	lim, ok := NormalizeResolution(limit)
	if !ok {
		return false, fmt.Errorf("档位分辨率配置无效：%s", strings.TrimSpace(limit))
	}
	return resolutionRank[req] > resolutionRank[lim], nil
}

// ModelAllowed is true when the whitelist is empty or contains code.
func ModelAllowed(allowed []string, code string) bool {
	if len(allowed) == 0 {
		return true
	}
	code = strings.TrimSpace(code)
	for _, item := range allowed {
		if strings.TrimSpace(item) == code {
			return true
		}
	}
	return false
}

// TierOption is a plan used to name the cheapest upgrade that unlocks a resolution.
type TierOption struct {
	Code          string
	Name          string
	Rank          int
	Enabled       bool
	MaxResolution string
}

// MinTierForResolution returns the enabled plan with the lowest rank that allows requested.
func MinTierForResolution(plans []TierOption, requested string) (code, name string, ok bool) {
	req, valid := NormalizeResolution(requested)
	if !valid {
		return "", "", false
	}
	bestRank := 0
	for _, plan := range plans {
		if !plan.Enabled {
			continue
		}
		limit, validLimit := NormalizeResolution(plan.MaxResolution)
		if !validLimit || resolutionRank[limit] < resolutionRank[req] {
			continue
		}
		if !ok || plan.Rank < bestRank {
			code, name, bestRank, ok = plan.Code, plan.Name, plan.Rank, true
		}
	}
	return code, name, ok
}

func ResolutionLimitError(currentTier, limit, requested, minCode, minName string) *EntitlementError {
	label := minName
	if label == "" {
		label = minCode
	}
	message := fmt.Sprintf("%s 需要 %s 及以上", requested, label)
	if label == "" {
		message = fmt.Sprintf("当前档位最高 %s", limit)
	}
	return &EntitlementError{
		Code:    TierErrResolution,
		Message: message,
		Details: map[string]any{
			"current_tier":  currentTier,
			"limit":         limit,
			"requested":     requested,
			"min_tier_code": minCode,
			"upgrade_path":  tierUpgradePath,
		},
	}
}

func ConcurrencyLimitError(currentTier string, limit, active int) *EntitlementError {
	return &EntitlementError{
		Code:    TierErrConcurrency,
		Message: fmt.Sprintf("当前档位最多同时进行 %d 个任务，请等待完成或升级", limit),
		Details: map[string]any{
			"current_tier": currentTier,
			"limit":        limit,
			"active_jobs":  active,
			"upgrade_path": tierUpgradePath,
		},
	}
}

func ModelLimitError(currentTier, modelCode string, allowed []string) *EntitlementError {
	if allowed == nil {
		allowed = []string{}
	}
	return &EntitlementError{
		Code:    TierErrModel,
		Message: "当前档位不能使用该型号",
		Details: map[string]any{
			"current_tier":        currentTier,
			"model_code":          modelCode,
			"allowed_model_codes": allowed,
			"upgrade_path":        tierUpgradePath,
		},
	}
}

// SubmitRequest is the slice of a task create that entitlements inspect.
type SubmitRequest struct {
	ModelCode           string
	RequestMode         string
	Resolution          string
	ResolutionExplicit  bool
	ResolutionAutomatic bool
}

// SubmitDecision is what the caller writes back onto the task params.
type SubmitDecision struct {
	Resolution             string
	ResolutionCappedFrom   string
	StripUpstreamWatermark bool
}

// EnforceSubmit checks model and video resolution. Automatic resolution is lowered
// to the tier cap. An explicit resolution above the cap is rejected.
func EnforceSubmit(snap TierSnapshot, plans []TierOption, req SubmitRequest) (SubmitDecision, *EntitlementError) {
	decision := SubmitDecision{Resolution: strings.TrimSpace(req.Resolution), StripUpstreamWatermark: true}
	if !ModelAllowed(snap.AllowedModelCodes, req.ModelCode) {
		return decision, ModelLimitError(snap.TierCode, strings.TrimSpace(req.ModelCode), snap.AllowedModelCodes)
	}
	if req.RequestMode != "video" || decision.Resolution == "" {
		return decision, nil
	}
	normalized, ok := NormalizeResolution(decision.Resolution)
	if !ok {
		return decision, ResolutionLimitError(snap.TierCode, snap.MaxResolution, decision.Resolution, "", "")
	}
	decision.Resolution = normalized
	exceeds, err := ResolutionExceeds(normalized, snap.MaxResolution)
	if err != nil {
		return decision, ResolutionLimitError(snap.TierCode, snap.MaxResolution, normalized, "", "")
	}
	if !exceeds {
		return decision, nil
	}
	if req.ResolutionAutomatic && !req.ResolutionExplicit {
		limit, _ := NormalizeResolution(snap.MaxResolution)
		decision.ResolutionCappedFrom = normalized
		decision.Resolution = limit
		return decision, nil
	}
	minCode, minName, _ := MinTierForResolution(plans, normalized)
	return decision, ResolutionLimitError(snap.TierCode, snap.MaxResolution, normalized, minCode, minName)
}

// ResolveFacts is everything DecideTier needs. The service loads it; tests build it.
type ResolveFacts struct {
	Enabled            bool
	Now                time.Time
	Override           *TierOverride
	Active             *ResolvedPlan
	HasRecharge        bool
	Free               Entitlements
	FreeConfigured     bool
	Recharge           Entitlements
	RechargeConfigured bool
	Plans              map[string]ResolvedPlan
}

// ResolvedPlan is a subscription plan's code and entitlements.
type ResolvedPlan struct {
	Code         string
	Name         string
	Entitlements Entitlements
}

// DecideTier applies the confirmed order: flag off, unexpired override, active
// purchase, paid recharge, otherwise free. A missing plan or config falls closed
// to the free tier.
func DecideTier(facts ResolveFacts) TierSnapshot {
	now := facts.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if !facts.Enabled {
		return snapshotFrom(TierSourceDisabled, TierSourceDisabled, "", "", UnrestrictedEntitlements(), now, nil)
	}
	free := facts.Free
	if !facts.FreeConfigured {
		free = DefaultFreeEntitlements()
	}
	recharge := facts.Recharge
	if !facts.RechargeConfigured {
		recharge = DefaultRechargeEntitlements()
	}
	if facts.Override != nil && facts.Override.ExpiresAt.After(now) {
		snap, ok := snapshotForCode(facts.Override.TierCode, facts, free, recharge, now)
		if ok {
			snap.TierSource = TierSourceOverride
			snap.Override = &TierOverride{
				TierCode:  facts.Override.TierCode,
				ExpiresAt: facts.Override.ExpiresAt,
				Reason:    facts.Override.Reason,
			}
			return snap
		}
		return snapshotFrom(TierCodeFree, TierSourceFree, "", "", free, now, nil)
	}
	if facts.Active != nil {
		return snapshotFrom(facts.Active.Code, TierSourceSubscription, facts.Active.Code, facts.Active.Name, facts.Active.Entitlements, now, nil)
	}
	if facts.HasRecharge {
		return snapshotFrom(TierCodeRecharge, TierSourceRecharge, "", "", recharge, now, nil)
	}
	return snapshotFrom(TierCodeFree, TierSourceFree, "", "", free, now, nil)
}

func snapshotForCode(code string, facts ResolveFacts, free, recharge Entitlements, now time.Time) (TierSnapshot, bool) {
	switch strings.TrimSpace(code) {
	case TierCodeFree:
		return snapshotFrom(TierCodeFree, TierSourceFree, "", "", free, now, nil), true
	case TierCodeRecharge:
		return snapshotFrom(TierCodeRecharge, TierSourceRecharge, "", "", recharge, now, nil), true
	default:
		plan, ok := facts.Plans[strings.TrimSpace(code)]
		if !ok {
			return TierSnapshot{}, false
		}
		return snapshotFrom(plan.Code, TierSourceSubscription, plan.Code, plan.Name, plan.Entitlements, now, nil), true
	}
}

func snapshotFrom(tierCode, source, planCode, planName string, ent Entitlements, now time.Time, override *TierOverride) TierSnapshot {
	codes := ent.AllowedModelCodes
	if codes == nil {
		codes = []string{}
	}
	return TierSnapshot{
		TierCode: tierCode, TierSource: source, PlanCode: planCode, PlanName: planName,
		MaxResolution: ent.MaxResolution, WatermarkRequired: ent.WatermarkRequired,
		CommercialUse: ent.CommercialUse, MaxConcurrentJobs: ent.MaxConcurrentJobs,
		QueuePriority: ent.QueuePriority, AllowedModelCodes: codes, ResolvedAt: now,
		Override: override,
	}
}

// ParseEntitlements reads a system config object. watermark and watermark_required
// are both accepted; watermark_required wins when both are present.
func ParseEntitlements(raw []byte) (Entitlements, error) {
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return Entitlements{}, err
	}
	ent := Entitlements{AllowedModelCodes: []string{}}
	resolution, _ := payload["max_resolution"].(string)
	normalized, ok := NormalizeResolution(resolution)
	if !ok {
		return Entitlements{}, fmt.Errorf("最高分辨率无效：%s", resolution)
	}
	ent.MaxResolution = normalized
	if _, exists := payload["watermark_required"]; exists {
		ent.WatermarkRequired = boolValue(payload["watermark_required"])
	} else {
		ent.WatermarkRequired = boolValue(payload["watermark"])
	}
	ent.CommercialUse = boolValue(payload["commercial_use"])
	jobs, ok := intValue(payload["max_concurrent_jobs"])
	if !ok || jobs < 1 || jobs > 100 {
		return Entitlements{}, errors.New("同时任务数必须在 1 到 100 之间")
	}
	ent.MaxConcurrentJobs = jobs
	priority, _ := payload["queue_priority"].(string)
	priority = strings.TrimSpace(priority)
	if priority != QueuePriorityNormal && priority != QueuePriorityHigh {
		return Entitlements{}, fmt.Errorf("排队优先级无效：%s", priority)
	}
	ent.QueuePriority = priority
	switch codes := payload["allowed_model_codes"].(type) {
	case nil:
	case []any:
		for _, item := range codes {
			code, _ := item.(string)
			code = strings.TrimSpace(code)
			if code != "" {
				ent.AllowedModelCodes = append(ent.AllowedModelCodes, code)
			}
		}
	default:
		return Entitlements{}, errors.New("可用型号必须是字符串数组")
	}
	return ent, nil
}

func boolValue(v any) bool {
	b, _ := v.(bool)
	return b
}

func intValue(v any) (int, bool) {
	switch n := v.(type) {
	case float64:
		if n != float64(int(n)) {
			return 0, false
		}
		return int(n), true
	case int:
		return n, true
	default:
		return 0, false
	}
}

// EntitlementService resolves a user's tier from the database.
type EntitlementService struct {
	db  *pgxpool.Pool
	now func() time.Time
}

func NewEntitlementService(db *pgxpool.Pool) *EntitlementService {
	return &EntitlementService{db: db, now: time.Now}
}

func (s *EntitlementService) SetUserOverride(ctx context.Context, userID int64, tierCode string, expiresAt time.Time, reason string, adminID int64) error {
	if s == nil || s.db == nil {
		return errors.New("权益服务未启用")
	}
	tierCode = strings.TrimSpace(tierCode)
	if tierCode == "" {
		return errors.New("档位代码不能为空")
	}
	if !expiresAt.After(s.now().UTC()) {
		return errors.New("截止时间必须晚于当前时间")
	}
	_, err := s.db.Exec(ctx, `
		INSERT INTO user_tier_overrides (user_id, tier_code, expires_at, reason, created_by, updated_by)
		VALUES ($1,$2,$3,$4,$5,$5)
		ON CONFLICT (user_id) DO UPDATE SET tier_code=EXCLUDED.tier_code, expires_at=EXCLUDED.expires_at,
		  reason=EXCLUDED.reason, updated_by=EXCLUDED.updated_by, updated_at=now()`,
		userID, tierCode, expiresAt.UTC(), strings.TrimSpace(reason), adminID)
	return err
}

func (s *EntitlementService) ClearUserOverride(ctx context.Context, userID int64) error {
	if s == nil || s.db == nil {
		return errors.New("权益服务未启用")
	}
	_, err := s.db.Exec(ctx, `DELETE FROM user_tier_overrides WHERE user_id=$1`, userID)
	return err
}

// Resolve loads the tier that applies to userID right now.
func (s *EntitlementService) Resolve(ctx context.Context, userID int64) (TierSnapshot, error) {
	if s == nil || s.db == nil {
		return TierSnapshot{}, errors.New("权益服务未启用")
	}
	now := s.now().UTC()
	facts := ResolveFacts{Now: now, Enabled: true, Plans: map[string]ResolvedPlan{}}
	enabled, seen, err := s.flagEnabled(ctx)
	if err != nil {
		return TierSnapshot{}, err
	}
	if seen {
		facts.Enabled = enabled
	}
	override, err := s.override(ctx, userID, now)
	if err != nil {
		return TierSnapshot{}, err
	}
	facts.Override = override
	active, err := s.activePlan(ctx, userID, now)
	if err != nil {
		return TierSnapshot{}, err
	}
	facts.Active = active
	hasRecharge, err := s.hasPaidRecharge(ctx, userID)
	if err != nil {
		return TierSnapshot{}, err
	}
	facts.HasRecharge = hasRecharge
	free, freeOK, recharge, rechargeOK, err := s.tierConfigs(ctx)
	if err != nil {
		return TierSnapshot{}, err
	}
	facts.Free, facts.FreeConfigured = free, freeOK
	facts.Recharge, facts.RechargeConfigured = recharge, rechargeOK
	if !freeOK {
		log.Printf("tier entitlements: user %d free config missing, using default free tier", userID)
	}
	if override != nil {
		plans, err := s.plansByCode(ctx)
		if err != nil {
			return TierSnapshot{}, err
		}
		facts.Plans = plans
	}
	return DecideTier(facts), nil
}

func (s *EntitlementService) flagEnabled(ctx context.Context) (enabled bool, seen bool, err error) {
	var raw []byte
	err = s.db.QueryRow(ctx, `SELECT value FROM system_configs WHERE key=$1`, configTierEnabled).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return true, false, nil
	}
	if err != nil {
		return false, false, err
	}
	var value bool
	if err := json.Unmarshal(raw, &value); err != nil {
		return false, true, fmt.Errorf("读取 %s 失败: %w", configTierEnabled, err)
	}
	return value, true, nil
}

func (s *EntitlementService) override(ctx context.Context, userID int64, now time.Time) (*TierOverride, error) {
	var item TierOverride
	err := s.db.QueryRow(ctx, `
		SELECT tier_code, expires_at, reason
		FROM user_tier_overrides
		WHERE user_id=$1 AND expires_at > $2`, userID, now).Scan(&item.TierCode, &item.ExpiresAt, &item.Reason)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func (s *EntitlementService) activePlan(ctx context.Context, userID int64, now time.Time) (*ResolvedPlan, error) {
	var plan ResolvedPlan
	var codes []byte
	err := s.db.QueryRow(ctx, `
		SELECT sp.code, sp.name, sp.max_resolution, sp.watermark_required, sp.commercial_use,
		       sp.max_concurrent_jobs, sp.queue_priority, sp.allowed_model_codes
		FROM subscription_purchases p
		JOIN subscription_plans sp ON sp.id = p.plan_id
		WHERE p.user_id=$1 AND p.starts_at <= $2 AND p.ends_at > $2
		ORDER BY p.ends_at DESC
		LIMIT 1`, userID, now).Scan(
		&plan.Code, &plan.Name, &plan.Entitlements.MaxResolution, &plan.Entitlements.WatermarkRequired,
		&plan.Entitlements.CommercialUse, &plan.Entitlements.MaxConcurrentJobs, &plan.Entitlements.QueuePriority, &codes)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	plan.Entitlements.AllowedModelCodes = []string{}
	if len(codes) > 0 {
		if err := json.Unmarshal(codes, &plan.Entitlements.AllowedModelCodes); err != nil {
			return nil, fmt.Errorf("读取套餐 %s 的可用型号失败: %w", plan.Code, err)
		}
	}
	return &plan, nil
}

// hasPaidRecharge is true after any successful credit top-up: an online recharge
// order, or a card/online ledger grant. Admin copy treats both as「充值用户」.
func (s *EntitlementService) hasPaidRecharge(ctx context.Context, userID int64) (bool, error) {
	var exists bool
	err := s.db.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM orders
			WHERE user_id=$1 AND order_type='recharge' AND status='paid'
		) OR EXISTS (
			SELECT 1 FROM wallet_transactions
			WHERE user_id=$1 AND direction='in' AND type IN ('card_recharge','online_recharge')
		)`, userID).Scan(&exists)
	return exists, err
}

func (s *EntitlementService) tierConfigs(ctx context.Context) (free Entitlements, freeOK bool, recharge Entitlements, rechargeOK bool, err error) {
	rows, err := s.db.Query(ctx, `SELECT key, value FROM system_configs WHERE key = ANY($1)`, []string{configTierFree, configTierRecharge})
	if err != nil {
		return Entitlements{}, false, Entitlements{}, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var raw []byte
		if err := rows.Scan(&key, &raw); err != nil {
			return Entitlements{}, false, Entitlements{}, false, err
		}
		ent, parseErr := ParseEntitlements(raw)
		if parseErr != nil {
			log.Printf("tier entitlements: config %s invalid: %v", key, parseErr)
			continue
		}
		switch key {
		case configTierFree:
			free, freeOK = ent, true
		case configTierRecharge:
			recharge, rechargeOK = ent, true
		}
	}
	return free, freeOK, recharge, rechargeOK, rows.Err()
}

// ResolveDefaultTiers picks free/recharge limits for the public plan catalog.
// Missing configs fall back to the shipped defaults so the marketing table always has values.
func ResolveDefaultTiers(free Entitlements, freeOK bool, recharge Entitlements, rechargeOK bool) (Entitlements, Entitlements) {
	outFree := DefaultFreeEntitlements()
	if freeOK {
		outFree = free
	}
	outRecharge := DefaultRechargeEntitlements()
	if rechargeOK {
		outRecharge = recharge
	}
	return outFree, outRecharge
}

// DefaultTierCatalog returns the configured free/recharge entitlements for /api/subscription-plans.
// On read failure it returns shipped defaults so the catalog page can still render.
func (s *EntitlementService) DefaultTierCatalog(ctx context.Context) (free Entitlements, recharge Entitlements) {
	if s == nil || s.db == nil {
		return DefaultFreeEntitlements(), DefaultRechargeEntitlements()
	}
	freeCfg, freeOK, rechargeCfg, rechargeOK, err := s.tierConfigs(ctx)
	if err != nil {
		log.Printf("tier entitlements: catalog read failed: %v", err)
		return DefaultFreeEntitlements(), DefaultRechargeEntitlements()
	}
	return ResolveDefaultTiers(freeCfg, freeOK, rechargeCfg, rechargeOK)
}

func (s *EntitlementService) plansByCode(ctx context.Context) (map[string]ResolvedPlan, error) {
	rows, err := s.db.Query(ctx, `
		SELECT code, name, max_resolution, watermark_required, commercial_use,
		       max_concurrent_jobs, queue_priority, allowed_model_codes
		FROM subscription_plans`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	plans := map[string]ResolvedPlan{}
	for rows.Next() {
		var plan ResolvedPlan
		var codes []byte
		if err := rows.Scan(&plan.Code, &plan.Name, &plan.Entitlements.MaxResolution, &plan.Entitlements.WatermarkRequired,
			&plan.Entitlements.CommercialUse, &plan.Entitlements.MaxConcurrentJobs, &plan.Entitlements.QueuePriority, &codes); err != nil {
			return nil, err
		}
		plan.Entitlements.AllowedModelCodes = []string{}
		if len(codes) > 0 {
			if err := json.Unmarshal(codes, &plan.Entitlements.AllowedModelCodes); err != nil {
				return nil, err
			}
		}
		plans[plan.Code] = plan
	}
	return plans, rows.Err()
}

// PlanOptions returns enabled plans for computing min_tier_code on resolution rejection.
func (s *EntitlementService) PlanOptions(ctx context.Context) ([]TierOption, error) {
	if s == nil || s.db == nil {
		return nil, nil
	}
	rows, err := s.db.Query(ctx, `
		SELECT code, name, tier_rank, is_enabled, max_resolution
		FROM subscription_plans
		WHERE is_enabled = true`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var options []TierOption
	for rows.Next() {
		var item TierOption
		if err := rows.Scan(&item.Code, &item.Name, &item.Rank, &item.Enabled, &item.MaxResolution); err != nil {
			return nil, err
		}
		options = append(options, item)
	}
	return options, rows.Err()
}

// ActiveJobs counts pending/running tasks and pending/running/canceling workflows.
// waiting_confirm workflows do not occupy a slot.
func (s *EntitlementService) ActiveJobs(ctx context.Context, userID int64) (int, error) {
	if s == nil || s.db == nil {
		return 0, nil
	}
	return countActiveJobs(ctx, s.db, userID)
}

// EnforceConcurrencyTx locks the user's wallet inside tx and rejects when active jobs
// already reached the tier limit.
func (s *EntitlementService) EnforceConcurrencyTx(ctx context.Context, tx pgx.Tx, userID int64, snap TierSnapshot) error {
	if snap.TierSource == TierSourceDisabled || snap.MaxConcurrentJobs <= 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `SELECT 1 FROM wallets WHERE user_id=$1 FOR UPDATE`, userID); err != nil {
		return err
	}
	active, err := countActiveJobs(ctx, tx, userID)
	if err != nil {
		return err
	}
	if active >= snap.MaxConcurrentJobs {
		return ConcurrencyLimitError(snap.TierCode, snap.MaxConcurrentJobs, active)
	}
	return nil
}

type jobCounter interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func countActiveJobs(ctx context.Context, q jobCounter, userID int64) (int, error) {
	var count int
	err := q.QueryRow(ctx, `
		SELECT
			(SELECT COUNT(*) FROM tasks WHERE user_id=$1 AND status IN ('pending','running'))
			+
			(SELECT COUNT(*) FROM workflow_projects WHERE user_id=$1 AND status IN ('pending','running','canceling'))`,
		userID).Scan(&count)
	return count, err
}

func MarshalTierSnapshot(snap TierSnapshot) ([]byte, error) {
	return json.Marshal(snap)
}
