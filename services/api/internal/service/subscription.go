package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/starai/api/internal/billing"
	"github.com/starai/api/internal/util"
)

// Monthly and annual plans (add-subscription-plans).
//
// Plans are bought through the existing one-time payment flow and never renew on their
// own. A user whose plan has not ended can only upgrade it; buying again opens once it
// ends. A paid purchase covers 1 or 12 monthly windows and starts right away. Only an
// order paid while another purchase is running (two payment pages opened before either was
// paid) queues up after the user's last purchase. Each window's credits are granted to the
// ledger when the window starts and expire when it ends, so credits never count before
// their window opens. An upgrade switches the current purchase to a higher plan at once:
// the current window gets the credit difference and the purchase's remaining windows use
// the new plan.

const (
	PlanTermMonth = "month"
	PlanTermYear  = "year"

	OrderTypeRecharge    = "recharge"
	OrderTypePlan        = "plan"
	OrderTypePlanUpgrade = "plan_upgrade"

	PurchaseActive = "active"
	PurchaseQueued = "queued"
	PurchaseEnded  = "ended"

	// Notification types; the web client shows localized titles for them.
	NotificationPlanExpiring  = "plan_expiring"
	NotificationPlanPurchased = "plan_purchased"
	NotificationPlanUpgraded  = "plan_upgraded"

	planReminderLead = 72 * time.Hour
	planGrantBatch   = 500
)

var (
	ErrPlanNotFound        = errors.New("套餐不存在或已下架")
	ErrPlanTermUnavailable = errors.New("该套餐不提供年付")
	ErrPlanTermInvalid     = errors.New("购买时长只能是月付或年付")
	ErrNoCurrentPlan       = errors.New("当前没有生效中的套餐，请直接购买")
	ErrUpgradeNotHigher    = errors.New("只能升级到更高档位的套餐；换低档套餐请在当前套餐到期后购买")
	ErrPlanActive          = errors.New("你已有生效中的套餐，到期前只能升级到更高档位，到期后可以重新购买")
	ErrUpgradeNoAnnual     = errors.New("目标套餐不提供年付，年付套餐不能升级到该套餐")
	ErrUpgradeNoGain       = errors.New("目标套餐的价格或每月算力不高于当前套餐，无法升级")
	ErrPlanServiceDisabled = errors.New("套餐服务未启用")
)

var planCodePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// planQuerier is implemented by both the pool and a transaction.
type planQuerier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, arguments ...any) (pgconn.CommandTag, error)
}

type SubscriptionService struct {
	db      *pgxpool.Pool
	billing *billing.Service
	payment *PaymentService
	// siteURL (BASE_URL) is preferred for payment return URLs.
	siteURL string
	now     func() time.Time
}

func NewSubscriptionService(db *pgxpool.Pool, billingSvc *billing.Service, payment *PaymentService, siteURL string) *SubscriptionService {
	s := &SubscriptionService{
		db: db, billing: billingSvc, payment: payment,
		siteURL: strings.TrimRight(strings.TrimSpace(siteURL), "/"),
		now:     time.Now,
	}
	if payment != nil {
		// Paid plan orders are completed by the payment service inside its transaction.
		payment.plans = s
	}
	return s
}

// ---------------------------------------------------------------------------
// Plans
// ---------------------------------------------------------------------------

// PlanDTO is a plan with prices in the platform payment currency.
type PlanDTO struct {
	ID             int64    `json:"-"`
	Code           string   `json:"code"`
	Name           string   `json:"name"`
	Description    string   `json:"description"`
	TierRank       int      `json:"tier_rank"`
	MonthlyCredits float64  `json:"monthly_credits"`
	MonthlyPrice   float64  `json:"monthly_price"`
	AnnualPrice    *float64 `json:"annual_price"`
	// AnnualSavingPercent compares the annual price with 12 monthly purchases.
	AnnualSavingPercent int          `json:"annual_saving_percent"`
	IsEnabled           bool         `json:"is_enabled"`
	SortOrder           int          `json:"sort_order"`
	Entitlements        Entitlements `json:"entitlements"`
	UpdatedAt           time.Time    `json:"updated_at"`
}

type PlanInput struct {
	Code           string        `json:"code"`
	Name           string        `json:"name"`
	Description    string        `json:"description"`
	TierRank       int           `json:"tier_rank"`
	MonthlyCredits float64       `json:"monthly_credits"`
	MonthlyPrice   float64       `json:"monthly_price"`
	AnnualPrice    *float64      `json:"annual_price"`
	IsEnabled      bool          `json:"is_enabled"`
	SortOrder      int           `json:"sort_order"`
	Entitlements   *Entitlements `json:"entitlements,omitempty"`
}

func (p PlanDTO) termPrice(term string) (float64, bool) {
	switch term {
	case PlanTermMonth:
		return p.MonthlyPrice, true
	case PlanTermYear:
		if p.AnnualPrice != nil {
			return *p.AnnualPrice, true
		}
	}
	return 0, false
}

func termMonths(term string) (int, bool) {
	switch term {
	case PlanTermMonth:
		return 1, true
	case PlanTermYear:
		return 12, true
	}
	return 0, false
}

func annualSavingPercent(monthly float64, annual *float64) int {
	if annual == nil || monthly <= 0 {
		return 0
	}
	full := monthly * 12
	if *annual >= full {
		return 0
	}
	return int(math.Round((full - *annual) / full * 100))
}

const planColumns = `id, code, name, description, tier_rank, monthly_credits::float8, monthly_price::float8,
	annual_price::float8, is_enabled, sort_order, max_resolution, watermark_required, commercial_use,
	max_concurrent_jobs, queue_priority, allowed_model_codes, updated_at`

func scanPlan(row pgx.Row) (PlanDTO, error) {
	var p PlanDTO
	var codes []byte
	err := row.Scan(&p.ID, &p.Code, &p.Name, &p.Description, &p.TierRank, &p.MonthlyCredits, &p.MonthlyPrice,
		&p.AnnualPrice, &p.IsEnabled, &p.SortOrder, &p.Entitlements.MaxResolution, &p.Entitlements.WatermarkRequired,
		&p.Entitlements.CommercialUse, &p.Entitlements.MaxConcurrentJobs, &p.Entitlements.QueuePriority, &codes, &p.UpdatedAt)
	p.Entitlements.AllowedModelCodes = []string{}
	if len(codes) > 0 {
		_ = json.Unmarshal(codes, &p.Entitlements.AllowedModelCodes)
	}
	p.AnnualSavingPercent = annualSavingPercent(p.MonthlyPrice, p.AnnualPrice)
	return p, err
}

// ListPlans returns plans ordered for display; disabled plans only when asked.
func (s *SubscriptionService) ListPlans(ctx context.Context, includeDisabled bool) ([]PlanDTO, error) {
	where := " WHERE is_enabled"
	if includeDisabled {
		where = ""
	}
	rows, err := s.db.Query(ctx, `SELECT `+planColumns+` FROM subscription_plans`+where+` ORDER BY sort_order, tier_rank, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	plans := []PlanDTO{}
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			return nil, err
		}
		plans = append(plans, p)
	}
	return plans, rows.Err()
}

// planByCode returns an enabled plan.
func (s *SubscriptionService) planByCode(ctx context.Context, q planQuerier, code string) (PlanDTO, error) {
	p, err := scanPlan(q.QueryRow(ctx, `SELECT `+planColumns+` FROM subscription_plans WHERE code=$1`, strings.TrimSpace(code)))
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !p.IsEnabled) {
		return PlanDTO{}, ErrPlanNotFound
	}
	return p, err
}

func (s *SubscriptionService) planByID(ctx context.Context, q planQuerier, id int64) (PlanDTO, error) {
	return scanPlan(q.QueryRow(ctx, `SELECT `+planColumns+` FROM subscription_plans WHERE id=$1`, id))
}

func finitePositive(v float64) bool {
	return v > 0 && !math.IsInf(v, 0) && !math.IsNaN(v)
}

// UpsertPlan creates or updates a plan by code. Prices are in the platform payment
// currency and must fit its smallest unit.
func (s *SubscriptionService) UpsertPlan(ctx context.Context, in PlanInput) (PlanDTO, error) {
	in.Code = strings.TrimSpace(in.Code)
	in.Name = strings.TrimSpace(in.Name)
	switch {
	case !planCodePattern.MatchString(in.Code):
		return PlanDTO{}, errors.New("套餐编码只能包含字母、数字、短横线和下划线，最长 64 个字符")
	case in.Name == "" || len([]rune(in.Name)) > 128:
		return PlanDTO{}, errors.New("请填写套餐名称（最多 128 个字符）")
	case !finitePositive(in.MonthlyCredits):
		return PlanDTO{}, errors.New("每月算力必须大于 0")
	case !finitePositive(in.MonthlyPrice):
		return PlanDTO{}, errors.New("月付价格必须大于 0")
	case in.AnnualPrice != nil && !finitePositive(*in.AnnualPrice):
		return PlanDTO{}, errors.New("年付价格必须大于 0；不提供年付请留空")
	}
	currency := s.currency(ctx)
	if !fitsCurrency(in.MonthlyPrice, currency) || (in.AnnualPrice != nil && !fitsCurrency(*in.AnnualPrice, currency)) {
		return PlanDTO{}, fmt.Errorf("价格的小数位数不符合当前支付币种 %s 的要求", currency)
	}
	ent := DefaultRechargeEntitlements()
	if in.Entitlements != nil {
		ent = *in.Entitlements
		if norm, ok := NormalizeResolution(ent.MaxResolution); ok {
			ent.MaxResolution = norm
		} else {
			return PlanDTO{}, errors.New("最高分辨率只能是 480p、720p 或 1080p")
		}
		if ent.MaxConcurrentJobs < 1 || ent.MaxConcurrentJobs > 100 {
			return PlanDTO{}, errors.New("同时任务数必须在 1 到 100 之间")
		}
		if ent.QueuePriority == "" {
			ent.QueuePriority = QueuePriorityNormal
		}
		if ent.QueuePriority != QueuePriorityNormal && ent.QueuePriority != QueuePriorityHigh {
			return PlanDTO{}, errors.New("排队优先级只能是 normal 或 high")
		}
		if ent.AllowedModelCodes == nil {
			ent.AllowedModelCodes = []string{}
		}
	}
	allowedJSON, _ := json.Marshal(ent.AllowedModelCodes)
	return scanPlan(s.db.QueryRow(ctx, `
		INSERT INTO subscription_plans (code, name, description, tier_rank, monthly_credits, monthly_price, annual_price, is_enabled, sort_order,
		  max_resolution, watermark_required, commercial_use, max_concurrent_jobs, queue_priority, allowed_model_codes)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
		ON CONFLICT (code) DO UPDATE SET name=EXCLUDED.name, description=EXCLUDED.description, tier_rank=EXCLUDED.tier_rank,
		  monthly_credits=EXCLUDED.monthly_credits, monthly_price=EXCLUDED.monthly_price, annual_price=EXCLUDED.annual_price,
		  is_enabled=EXCLUDED.is_enabled, sort_order=EXCLUDED.sort_order,
		  max_resolution=EXCLUDED.max_resolution, watermark_required=EXCLUDED.watermark_required,
		  commercial_use=EXCLUDED.commercial_use, max_concurrent_jobs=EXCLUDED.max_concurrent_jobs,
		  queue_priority=EXCLUDED.queue_priority, allowed_model_codes=EXCLUDED.allowed_model_codes, updated_at=now()
		RETURNING `+planColumns,
		in.Code, in.Name, strings.TrimSpace(in.Description), in.TierRank, roundCredits(in.MonthlyCredits),
		in.MonthlyPrice, in.AnnualPrice, in.IsEnabled, in.SortOrder,
		ent.MaxResolution, ent.WatermarkRequired, ent.CommercialUse, ent.MaxConcurrentJobs, ent.QueuePriority, allowedJSON))
}

// currency is the platform payment currency used for plan prices and orders.
func (s *SubscriptionService) currency(ctx context.Context) string {
	if s.payment != nil {
		if cfg, err := s.payment.ProviderConfig(ctx); err == nil && normalizeCurrency(cfg.Currency) != "" {
			return normalizeCurrency(cfg.Currency)
		}
	}
	return "USD"
}

// roundToCurrency rounds an amount to the smallest unit of the currency (JPY: whole yen).
func roundToCurrency(amount float64, currency string) float64 {
	exponent, err := stripeCurrencyExponent(currency)
	if err != nil {
		exponent = 2
	}
	factor := math.Pow10(exponent)
	return math.Round(amount*factor) / factor
}

func fitsCurrency(amount float64, currency string) bool {
	_, err := providerAmountString(amount, currency)
	return err == nil
}

// ---------------------------------------------------------------------------
// Purchases and grants
// ---------------------------------------------------------------------------

type PlanPurchaseDTO struct {
	ID       int64   `json:"-"`
	PublicID string  `json:"public_id"`
	UserID   int64   `json:"-"`
	PlanID   int64   `json:"-"`
	PlanCode string  `json:"plan_code"`
	PlanName string  `json:"plan_name"`
	TierRank int     `json:"tier_rank"`
	Term     string  `json:"term"`
	Months   int     `json:"months"`
	OrderNo  string  `json:"order_no"`
	Amount   float64 `json:"amount"`
	// PaidTotal is the first payment plus the purchase's paid upgrades. Only the admin
	// list and detail set it.
	PaidTotal    float64   `json:"paid_total,omitempty"`
	Currency     string    `json:"currency"`
	StartsAt     time.Time `json:"starts_at"`
	EndsAt       time.Time `json:"ends_at"`
	Status       string    `json:"status"`
	CreatedAt    time.Time `json:"created_at"`
	UserPublicID string    `json:"user_public_id,omitempty"`
	Nickname     string    `json:"nickname,omitempty"`
}

type PlanGrantDTO struct {
	ID               int64      `json:"id"`
	PurchasePublicID string     `json:"purchase_public_id"`
	MonthIndex       int        `json:"month_index"`
	Months           int        `json:"months"`
	Kind             string     `json:"kind"`
	PlanName         string     `json:"plan_name"`
	Credits          float64    `json:"credits"`
	WindowStart      time.Time  `json:"window_start"`
	WindowEnd        time.Time  `json:"window_end"`
	GrantedAt        *time.Time `json:"granted_at"`
	OrderNo          string     `json:"order_no"`
}

const purchaseColumns = `p.id, p.public_id, p.user_id, p.plan_id, sp.code, sp.name, sp.tier_rank, p.term, p.months, p.order_no,
	p.amount::float8, p.currency, p.starts_at, p.ends_at, p.created_at, u.public_id, COALESCE(u.nickname,'')`

const purchaseFrom = ` FROM subscription_purchases p
	JOIN subscription_plans sp ON sp.id = p.plan_id
	JOIN users u ON u.id = p.user_id`

const grantColumns = `g.id, p.public_id, g.month_index, p.months, g.kind, sp.name, g.credits::float8,
	g.window_start, g.window_end, g.granted_at, g.order_no`

const grantFrom = ` FROM subscription_grants g
	JOIN subscription_purchases p ON p.id = g.purchase_id
	JOIN subscription_plans sp ON sp.id = g.plan_id`

func purchaseStatus(start, end, now time.Time) string {
	switch {
	case start.After(now):
		return PurchaseQueued
	case !end.After(now):
		return PurchaseEnded
	}
	return PurchaseActive
}

func scanPurchase(row pgx.Row, now time.Time) (PlanPurchaseDTO, error) {
	var p PlanPurchaseDTO
	err := row.Scan(&p.ID, &p.PublicID, &p.UserID, &p.PlanID, &p.PlanCode, &p.PlanName, &p.TierRank, &p.Term, &p.Months,
		&p.OrderNo, &p.Amount, &p.Currency, &p.StartsAt, &p.EndsAt, &p.CreatedAt, &p.UserPublicID, &p.Nickname)
	p.Status = purchaseStatus(p.StartsAt, p.EndsAt, now)
	return p, err
}

func collectPurchases(rows pgx.Rows, now time.Time) ([]PlanPurchaseDTO, error) {
	defer rows.Close()
	items := []PlanPurchaseDTO{}
	for rows.Next() {
		p, err := scanPurchase(rows, now)
		if err != nil {
			return nil, err
		}
		items = append(items, p)
	}
	return items, rows.Err()
}

func collectGrants(rows pgx.Rows) ([]PlanGrantDTO, error) {
	defer rows.Close()
	items := []PlanGrantDTO{}
	for rows.Next() {
		var g PlanGrantDTO
		if err := rows.Scan(&g.ID, &g.PurchasePublicID, &g.MonthIndex, &g.Months, &g.Kind, &g.PlanName, &g.Credits,
			&g.WindowStart, &g.WindowEnd, &g.GrantedAt, &g.OrderNo); err != nil {
			return nil, err
		}
		items = append(items, g)
	}
	return items, rows.Err()
}

// addMonthsClamped adds months to t, keeping the day of month of anchor and using the
// last day of the month when that day does not exist (Jan 31 + 1 month = Feb 28/29).
func addMonthsClamped(anchor time.Time, months int) time.Time {
	y, m, d := anchor.Date()
	first := time.Date(y, m+time.Month(months), 1, anchor.Hour(), anchor.Minute(), anchor.Second(), anchor.Nanosecond(), anchor.Location())
	last := time.Date(first.Year(), first.Month()+1, 0, 0, 0, 0, 0, anchor.Location()).Day()
	if d > last {
		d = last
	}
	return time.Date(first.Year(), first.Month(), d, anchor.Hour(), anchor.Minute(), anchor.Second(), anchor.Nanosecond(), anchor.Location())
}

// CurrentPlanDTO is the month window that covers now.
type CurrentPlanDTO struct {
	Purchase    PlanPurchaseDTO `json:"purchase"`
	Plan        PlanDTO         `json:"plan"`
	MonthIndex  int             `json:"month_index"`
	WindowStart time.Time       `json:"window_start"`
	WindowEnd   time.Time       `json:"window_end"`
	// Credits for this month, including upgrade top-ups.
	Credits float64 `json:"credits"`
}

func (s *SubscriptionService) currentWindow(ctx context.Context, q planQuerier, userID int64, now time.Time) (*CurrentPlanDTO, error) {
	var cur CurrentPlanDTO
	var purchaseID int64
	var monthCredits float64
	err := q.QueryRow(ctx, `
		SELECT purchase_id, month_index, window_start, window_end, credits::float8
		FROM subscription_grants
		WHERE user_id=$1 AND kind='month' AND window_start <= $2 AND window_end > $2
		ORDER BY window_start DESC, id DESC LIMIT 1`, userID, now,
	).Scan(&purchaseID, &cur.MonthIndex, &cur.WindowStart, &cur.WindowEnd, &monthCredits)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var topUps float64
	if err := q.QueryRow(ctx, `
		SELECT COALESCE(SUM(credits),0)::float8 FROM subscription_grants
		WHERE purchase_id=$1 AND month_index=$2 AND kind='upgrade'`, purchaseID, cur.MonthIndex).Scan(&topUps); err != nil {
		return nil, err
	}
	cur.Credits = roundCredits(monthCredits + topUps)
	if cur.Purchase, err = scanPurchase(q.QueryRow(ctx, `SELECT `+purchaseColumns+purchaseFrom+` WHERE p.id=$1`, purchaseID), now); err != nil {
		return nil, err
	}
	if cur.Plan, err = s.planByID(ctx, q, cur.Purchase.PlanID); err != nil {
		return nil, err
	}
	return &cur, nil
}

// ---------------------------------------------------------------------------
// User view
// ---------------------------------------------------------------------------

// PurchasePreviewDTO is when a purchase made now would start and end.
type PurchasePreviewDTO struct {
	StartsAt    time.Time `json:"starts_at"`
	MonthEndsAt time.Time `json:"month_ends_at"`
	YearEndsAt  time.Time `json:"year_ends_at"`
	// Extends is true when the purchase would start after the user's current plans.
	Extends bool `json:"extends"`
}

type UpgradeQuoteDTO struct {
	PlanCode        string    `json:"plan_code"`
	PlanName        string    `json:"plan_name"`
	Term            string    `json:"term"`
	Amount          float64   `json:"amount"`
	Currency        string    `json:"currency"`
	RemainingMonths int       `json:"remaining_months"`
	CreditsNow      float64   `json:"credits_now"`
	MonthlyCredits  float64   `json:"monthly_credits"`
	WindowEnd       time.Time `json:"window_end"`
	PurchaseEndsAt  time.Time `json:"purchase_ends_at"`
	Available       bool      `json:"available"`
	Reason          string    `json:"reason,omitempty"`
	// ReasonCode lets the client show the reason in the user's language:
	// no_annual, no_gain, not_higher or unavailable.
	ReasonCode string `json:"reason_code,omitempty"`

	purchaseID int64
	fromMonth  int
	planID     int64
}

type MyPlanDTO struct {
	Currency         string            `json:"currency"`
	Plans            []PlanDTO         `json:"plans"`
	Current          *CurrentPlanDTO   `json:"current"`
	MembershipEndsAt *time.Time        `json:"membership_ends_at"`
	Queued           []PlanPurchaseDTO `json:"queued"`
	Purchases        []PlanPurchaseDTO `json:"purchases"`
	// Payments lists each paid purchase and upgrade with the amount actually paid.
	Payments []PlanPaymentDTO   `json:"payments"`
	Upcoming []PlanGrantDTO     `json:"upcoming"`
	Grants   []PlanGrantDTO     `json:"grants"`
	Preview  PurchasePreviewDTO `json:"preview"`
	Upgrades []UpgradeQuoteDTO  `json:"upgrades"`
}

// previewFrom returns when a purchase made now would run. Months are counted in UTC.
func previewFrom(lastEnd *time.Time, now time.Time) PurchasePreviewDTO {
	start, extends := now.UTC(), false
	if lastEnd != nil && lastEnd.After(now) {
		start, extends = lastEnd.UTC(), true
	}
	return PurchasePreviewDTO{StartsAt: start, MonthEndsAt: addMonthsClamped(start, 1), YearEndsAt: addMonthsClamped(start, 12), Extends: extends}
}

// quoteUpgrade prices an upgrade of the current purchase to target:
// (target price - current plan price) * remaining months / purchase months, using the
// monthly or annual price of the purchase's term, rounded to the currency's smallest unit.
// The credit difference is what the current month gets right away.
func quoteUpgrade(cur *CurrentPlanDTO, target PlanDTO, currency string) (UpgradeQuoteDTO, error) {
	q := UpgradeQuoteDTO{
		PlanCode: target.Code, PlanName: target.Name, Term: cur.Purchase.Term, Currency: currency,
		RemainingMonths: cur.Purchase.Months - cur.MonthIndex + 1, MonthlyCredits: target.MonthlyCredits,
		WindowEnd: cur.WindowEnd, PurchaseEndsAt: cur.Purchase.EndsAt,
		purchaseID: cur.Purchase.ID, fromMonth: cur.MonthIndex, planID: target.ID,
	}
	if !target.IsEnabled {
		return q, ErrPlanNotFound
	}
	if target.TierRank <= cur.Plan.TierRank {
		return q, ErrUpgradeNotHigher
	}
	targetPrice, ok := target.termPrice(cur.Purchase.Term)
	if !ok {
		return q, ErrUpgradeNoAnnual
	}
	basePrice, ok := cur.Plan.termPrice(cur.Purchase.Term)
	if !ok {
		// The current plan no longer has a price for this term: use what was paid.
		basePrice = cur.Purchase.Amount
	}
	q.Amount = roundToCurrency((targetPrice-basePrice)*float64(q.RemainingMonths)/float64(cur.Purchase.Months), currency)
	q.CreditsNow = roundCredits(target.MonthlyCredits - cur.Credits)
	if q.Amount <= 0 || q.CreditsNow <= 0 {
		return q, ErrUpgradeNoGain
	}
	q.Available = true
	return q, nil
}

func upgradeReasonCode(err error) string {
	switch {
	case errors.Is(err, ErrUpgradeNoAnnual):
		return "no_annual"
	case errors.Is(err, ErrUpgradeNoGain):
		return "no_gain"
	case errors.Is(err, ErrUpgradeNotHigher):
		return "not_higher"
	}
	return "unavailable"
}

// PlanPaymentDTO is one paid plan order, a purchase or an upgrade, with the amount actually
// paid: an upgrade's is the price difference. The plan is the one that order bought or
// upgraded to; a purchase itself shows its current plan once upgraded, but keeps the
// amount of its first payment.
type PlanPaymentDTO struct {
	OrderNo   string    `json:"order_no"`
	OrderType string    `json:"order_type"`
	PlanName  string    `json:"plan_name"`
	Term      string    `json:"term"`
	Amount    float64   `json:"amount"`
	Currency  string    `json:"currency"`
	PaidAt    time.Time `json:"paid_at"`
}

// userPayments lists the user's paid plan orders, newest first.
func (s *SubscriptionService) userPayments(ctx context.Context, userID int64) ([]PlanPaymentDTO, error) {
	rows, err := s.db.Query(ctx, `
		SELECT o.order_no, o.order_type, COALESCE(sp.name, ''), COALESCE(o.plan_term, ''), o.amount::float8,
		       COALESCE(o.currency, ''), COALESCE(o.paid_at, o.created_at)
		FROM orders o
		LEFT JOIN subscription_plans sp ON sp.id = o.subscription_plan_id
		WHERE o.user_id=$1 AND o.status='paid' AND o.order_type IN ($2, $3)
		ORDER BY COALESCE(o.paid_at, o.created_at) DESC, o.id DESC LIMIT 50`, userID, OrderTypePlan, OrderTypePlanUpgrade)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []PlanPaymentDTO{}
	for rows.Next() {
		var p PlanPaymentDTO
		if err := rows.Scan(&p.OrderNo, &p.OrderType, &p.PlanName, &p.Term, &p.Amount, &p.Currency, &p.PaidAt); err != nil {
			return nil, err
		}
		items = append(items, p)
	}
	return items, rows.Err()
}

// MyPlan returns everything the "my plan" and plans pages show for a user.
func (s *SubscriptionService) MyPlan(ctx context.Context, userID int64) (*MyPlanDTO, error) {
	now := s.now()
	out := &MyPlanDTO{
		Currency: s.currency(ctx), Queued: []PlanPurchaseDTO{}, Upgrades: []UpgradeQuoteDTO{},
	}
	var err error
	if out.Plans, err = s.ListPlans(ctx, false); err != nil {
		return nil, err
	}
	if out.Current, err = s.currentWindow(ctx, s.db, userID, now); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+purchaseColumns+purchaseFrom+`
		WHERE p.user_id=$1 ORDER BY p.starts_at DESC, p.id DESC LIMIT 24`, userID)
	if err != nil {
		return nil, err
	}
	if out.Purchases, err = collectPurchases(rows, now); err != nil {
		return nil, err
	}
	for i := len(out.Purchases) - 1; i >= 0; i-- {
		out.Purchases[i].UserPublicID, out.Purchases[i].Nickname = "", ""
		if out.Purchases[i].Status == PurchaseQueued {
			out.Queued = append(out.Queued, out.Purchases[i])
		}
	}
	if out.Current != nil {
		out.Current.Purchase.UserPublicID, out.Current.Purchase.Nickname = "", ""
	}
	if err := s.db.QueryRow(ctx, `SELECT MAX(ends_at) FROM subscription_purchases WHERE user_id=$1 AND ends_at > $2`,
		userID, now).Scan(&out.MembershipEndsAt); err != nil {
		return nil, err
	}
	out.Preview = previewFrom(out.MembershipEndsAt, now)
	if rows, err = s.db.Query(ctx, `SELECT `+grantColumns+grantFrom+`
		WHERE g.user_id=$1 AND g.granted_at IS NULL ORDER BY g.window_start, g.id LIMIT 12`, userID); err != nil {
		return nil, err
	}
	if out.Upcoming, err = collectGrants(rows); err != nil {
		return nil, err
	}
	if rows, err = s.db.Query(ctx, `SELECT `+grantColumns+grantFrom+`
		WHERE g.user_id=$1 AND g.granted_at IS NOT NULL ORDER BY g.granted_at DESC, g.id DESC LIMIT 24`, userID); err != nil {
		return nil, err
	}
	if out.Grants, err = collectGrants(rows); err != nil {
		return nil, err
	}
	if out.Payments, err = s.userPayments(ctx, userID); err != nil {
		return nil, err
	}
	if out.Current != nil {
		for _, plan := range out.Plans {
			if plan.TierRank <= out.Current.Plan.TierRank {
				continue
			}
			q, err := quoteUpgrade(out.Current, plan, out.Currency)
			if err != nil {
				q.Reason, q.ReasonCode = err.Error(), upgradeReasonCode(err)
			}
			out.Upgrades = append(out.Upgrades, q)
		}
	}
	return out, nil
}

// ---------------------------------------------------------------------------
// Orders
// ---------------------------------------------------------------------------

func (s *SubscriptionService) returnBase(siteBase string) string {
	if s.siteURL != "" {
		return s.siteURL
	}
	return strings.TrimRight(strings.TrimSpace(siteBase), "/")
}

func planProductName(name, term string) string {
	if term == PlanTermYear {
		return name + " (12 months)"
	}
	return name + " (1 month)"
}

// CreatePlanOrder creates a payment order for buying a plan. siteBase is used for the
// payment return URLs when BASE_URL is not configured. With mock (development only) the
// order is paid at once and the purchase takes effect immediately. A user whose plan has
// not ended (running or queued) cannot buy in advance and gets ErrPlanActive: only an
// upgrade is offered until it ends.
func (s *SubscriptionService) CreatePlanOrder(ctx context.Context, userID int64, planCode, term string, mock bool, siteBase string) (*OrderDTO, error) {
	var active bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM subscription_purchases WHERE user_id=$1 AND ends_at > $2)`,
		userID, s.now()).Scan(&active); err != nil {
		return nil, err
	}
	if active {
		return nil, ErrPlanActive
	}
	spec, err := s.purchaseSpec(ctx, planCode, term, siteBase)
	if err != nil {
		return nil, err
	}
	return s.payment.createPlanOrder(ctx, userID, spec, mock)
}

// CreateUpgradeOrder creates a payment order that upgrades the user's current purchase.
func (s *SubscriptionService) CreateUpgradeOrder(ctx context.Context, userID int64, planCode string, mock bool, siteBase string) (*OrderDTO, error) {
	spec, err := s.upgradeSpec(ctx, userID, planCode, siteBase)
	if err != nil {
		return nil, err
	}
	return s.payment.createPlanOrder(ctx, userID, spec, mock)
}

func (s *SubscriptionService) purchaseSpec(ctx context.Context, planCode, term, siteBase string) (planOrderSpec, error) {
	plan, err := s.planByCode(ctx, s.db, planCode)
	if err != nil {
		return planOrderSpec{}, err
	}
	months, ok := termMonths(term)
	if !ok {
		return planOrderSpec{}, ErrPlanTermInvalid
	}
	price, ok := plan.termPrice(term)
	if !ok {
		return planOrderSpec{}, ErrPlanTermUnavailable
	}
	return planOrderSpec{
		OrderType: OrderTypePlan, PlanID: plan.ID, PlanName: plan.Name, Term: term,
		MonthlyCredits: plan.MonthlyCredits, TotalCredits: plan.MonthlyCredits * float64(months), Amount: price,
		ProductName: planProductName(plan.Name, term), ReturnBase: s.returnBase(siteBase),
	}, nil
}

func (s *SubscriptionService) upgradeSpec(ctx context.Context, userID int64, planCode, siteBase string) (planOrderSpec, error) {
	target, err := s.planByCode(ctx, s.db, planCode)
	if err != nil {
		return planOrderSpec{}, err
	}
	cur, err := s.currentWindow(ctx, s.db, userID, s.now())
	if err != nil {
		return planOrderSpec{}, err
	}
	if cur == nil {
		return planOrderSpec{}, ErrNoCurrentPlan
	}
	q, err := quoteUpgrade(cur, target, s.currency(ctx))
	if err != nil {
		return planOrderSpec{}, err
	}
	return planOrderSpec{
		OrderType: OrderTypePlanUpgrade, PlanID: q.planID, PlanName: target.Name, Term: cur.Purchase.Term,
		PurchaseID: q.purchaseID, FromMonth: q.fromMonth, MonthlyCredits: q.CreditsNow,
		TotalCredits: q.CreditsNow * float64(q.RemainingMonths), Amount: q.Amount,
		ProductName: "Upgrade to " + target.Name, ReturnBase: s.returnBase(siteBase),
	}, nil
}

// paidPlanOrder is a plan order that has just been paid.
type paidPlanOrder struct {
	OrderNo        string
	OrderType      string
	UserID         int64
	Amount         float64
	Currency       string
	PlanID         int64
	Term           string
	PurchaseID     int64
	FromMonth      int
	MonthlyCredits float64
}

// applyPaidOrderTx makes a paid plan order take effect inside the order's transaction and
// returns the plan name.
func (s *SubscriptionService) applyPaidOrderTx(ctx context.Context, tx pgx.Tx, o paidPlanOrder) (string, error) {
	// One user's plan changes are serialized so that queued purchases never overlap.
	if _, err := tx.Exec(ctx, `SELECT id FROM users WHERE id=$1 FOR UPDATE`, o.UserID); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO wallets (user_id) VALUES ($1) ON CONFLICT (user_id) DO NOTHING`, o.UserID); err != nil {
		return "", err
	}
	switch o.OrderType {
	case OrderTypePlan:
		return s.applyPurchaseTx(ctx, tx, o)
	case OrderTypePlanUpgrade:
		return s.applyUpgradeTx(ctx, tx, o)
	}
	return "", fmt.Errorf("unknown plan order type %q", o.OrderType)
}

// applyPurchaseTx starts the purchase and creates its monthly windows with the credits
// recorded on the order. CreatePlanOrder refuses orders while a plan is running, but an
// order created before can still be paid then; a paid order cannot be refused, so that
// purchase starts after the user's last purchase instead of overlapping it. A purchase
// that starts now gets its first month right away; GrantDue grants a queued purchase's
// months as they start.
func (s *SubscriptionService) applyPurchaseTx(ctx context.Context, tx pgx.Tx, o paidPlanOrder) (string, error) {
	plan, err := s.planByID(ctx, tx, o.PlanID)
	if err != nil {
		return "", err
	}
	months, ok := termMonths(o.Term)
	if !ok {
		return "", ErrPlanTermInvalid
	}
	credits := o.MonthlyCredits
	if credits <= 0 {
		credits = plan.MonthlyCredits
	}
	now := s.now()
	var lastEnd *time.Time
	if err := tx.QueryRow(ctx, `SELECT MAX(ends_at) FROM subscription_purchases WHERE user_id=$1`, o.UserID).Scan(&lastEnd); err != nil {
		return "", err
	}
	preview := previewFrom(lastEnd, now)
	start := preview.StartsAt
	var purchaseID int64
	if err := tx.QueryRow(ctx, `
		INSERT INTO subscription_purchases (public_id, user_id, plan_id, term, months, order_no, amount, currency, starts_at, ends_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`,
		util.NewPublicID("plp"), o.UserID, plan.ID, o.Term, months, o.OrderNo, o.Amount, o.Currency, start, addMonthsClamped(start, months),
	).Scan(&purchaseID); err != nil {
		return "", err
	}
	var firstID int64
	for k := 1; k <= months; k++ {
		var id int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO subscription_grants (purchase_id, user_id, month_index, kind, plan_id, credits, window_start, window_end, grant_key, order_no)
			VALUES ($1,$2,$3,'month',$4,$5,$6,$7,$8,$9) RETURNING id`,
			purchaseID, o.UserID, k, plan.ID, credits, addMonthsClamped(start, k-1), addMonthsClamped(start, k),
			fmt.Sprintf("plan:%d:m%d", purchaseID, k), o.OrderNo,
		).Scan(&id); err != nil {
			return "", err
		}
		if k == 1 {
			firstID = id
		}
	}
	// A queued purchase's first month waits for GrantDue like its other months: credits
	// for a month that has not started must not show up in the user's balance.
	if !preview.Extends {
		if _, err := s.grantRowTx(ctx, tx, firstID, nil); err != nil {
			return "", err
		}
	}
	return plan.Name, nil
}

// applyUpgradeTx switches the purchase to the target plan from the month recorded on the
// order: months already granted get the difference now, months still pending get it
// added to their credits.
func (s *SubscriptionService) applyUpgradeTx(ctx context.Context, tx pgx.Tx, o paidPlanOrder) (string, error) {
	target, err := s.planByID(ctx, tx, o.PlanID)
	if err != nil {
		return "", err
	}
	if o.MonthlyCredits <= 0 || o.PurchaseID <= 0 || o.FromMonth <= 0 {
		return "", errors.New("升级订单缺少升级信息")
	}
	var owner int64
	if err := tx.QueryRow(ctx, `SELECT user_id FROM subscription_purchases WHERE id=$1 FOR UPDATE`, o.PurchaseID).Scan(&owner); err != nil {
		return "", err
	}
	if owner != o.UserID {
		return "", errors.New("升级订单与套餐购买不匹配")
	}
	type window struct {
		id         int64
		month      int
		start, end time.Time
		granted    bool
	}
	rows, err := tx.Query(ctx, `
		SELECT id, month_index, window_start, window_end, granted_at IS NOT NULL
		FROM subscription_grants WHERE purchase_id=$1 AND kind='month' ORDER BY month_index FOR UPDATE`, o.PurchaseID)
	if err != nil {
		return "", err
	}
	var windows []window
	for rows.Next() {
		var w window
		if err := rows.Scan(&w.id, &w.month, &w.start, &w.end, &w.granted); err != nil {
			rows.Close()
			return "", err
		}
		windows = append(windows, w)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return "", err
	}
	now := s.now()
	// A late payment can confirm after some upgraded months have ended. Their top-ups stay
	// usable until the purchase's next open month ends, or for a month once it has ended.
	var openEnd *time.Time
	for _, w := range windows {
		if w.end.After(now) {
			end := w.end
			openEnd = &end
			break
		}
	}
	for _, w := range windows {
		if w.month < o.FromMonth {
			continue
		}
		if !w.granted {
			if _, err := tx.Exec(ctx, `UPDATE subscription_grants SET credits = credits + $2, plan_id = $3 WHERE id=$1`,
				w.id, o.MonthlyCredits, target.ID); err != nil {
				return "", err
			}
			continue
		}
		expiry := w.end
		if !expiry.After(now) {
			if openEnd != nil {
				expiry = *openEnd
			} else {
				expiry = addMonthsClamped(now.UTC(), 1)
			}
		}
		var id int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO subscription_grants (purchase_id, user_id, month_index, kind, plan_id, credits, window_start, window_end, grant_key, order_no)
			VALUES ($1,$2,$3,'upgrade',$4,$5,$6,$7,$8,$9) RETURNING id`,
			o.PurchaseID, o.UserID, w.month, target.ID, o.MonthlyCredits, w.start, w.end,
			fmt.Sprintf("plan:%d:up:%s:m%d", o.PurchaseID, o.OrderNo, w.month), o.OrderNo,
		).Scan(&id); err != nil {
			return "", err
		}
		if _, err := s.grantRowTx(ctx, tx, id, &expiry); err != nil {
			return "", err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE subscription_purchases SET plan_id=$2, updated_at=now() WHERE id=$1`, o.PurchaseID, target.ID); err != nil {
		return "", err
	}
	return target.Name, nil
}

// grantRowTx credits one subscription_grants row to the ledger unless it was granted
// before. expiresAt overrides the window end (late upgrade top-ups).
func (s *SubscriptionService) grantRowTx(ctx context.Context, tx pgx.Tx, id int64, expiresAt *time.Time) (bool, error) {
	var (
		userID                           int64
		month, months                    int
		kind, key, planName, purchasePub string
		credits                          float64
		windowEnd                        time.Time
		grantedAt                        *time.Time
	)
	err := tx.QueryRow(ctx, `
		SELECT g.user_id, g.month_index, p.months, g.kind, g.grant_key, sp.name, p.public_id, g.credits::float8, g.window_end, g.granted_at
		FROM subscription_grants g
		JOIN subscription_purchases p ON p.id = g.purchase_id
		JOIN subscription_plans sp ON sp.id = g.plan_id
		WHERE g.id=$1 FOR UPDATE OF g`, id,
	).Scan(&userID, &month, &months, &kind, &key, &planName, &purchasePub, &credits, &windowEnd, &grantedAt)
	if err != nil {
		return false, err
	}
	if grantedAt != nil {
		return false, nil
	}
	now := s.now()
	expiry := windowEnd
	if expiresAt != nil {
		expiry = *expiresAt
	}
	if !expiry.After(now) {
		// The window ended before it could be granted (long downtime): keep the paid
		// credits usable for a day instead of creating an already expired lot.
		expiry = now.Add(24 * time.Hour)
	}
	txType, remark := "subscription_grant", fmt.Sprintf("包月套餐：%s 第 %d/%d 个月", planName, month, months)
	if kind == "upgrade" {
		txType, remark = "subscription_upgrade", fmt.Sprintf("套餐升级补发：%s 第 %d/%d 个月", planName, month, months)
	}
	res, err := billing.GrantTx(ctx, tx, billing.GrantInput{
		UserID: userID, Amount: credits, Source: billing.SourceSubscription, ExpiresAt: &expiry,
		GrantKey: "sub:" + key, TxType: txType, RefType: "subscription", RefID: purchasePub, Remark: remark,
	})
	if err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE subscription_grants SET granted_at=$2, lot_id=$3 WHERE id=$1`, id, now, res.LotID); err != nil {
		return false, err
	}
	return true, nil
}

// ---------------------------------------------------------------------------
// Scheduled work
// ---------------------------------------------------------------------------

// RunScheduled grants the monthly credits that are due and sends expiry reminders.
func (s *SubscriptionService) RunScheduled(ctx context.Context) (granted, reminded int, err error) {
	granted, err = s.GrantDue(ctx)
	sent, remindErr := s.SendExpiryReminders(ctx)
	if err == nil {
		err = remindErr
	}
	return granted, sent, err
}

// GrantDue grants every pending month whose window has started. Each grant commits on
// its own, so one failure does not hold back the others.
func (s *SubscriptionService) GrantDue(ctx context.Context) (int, error) {
	granted := 0
	var firstErr error
	for batch := 0; batch < 20; batch++ {
		rows, err := s.db.Query(ctx, `
			SELECT id FROM subscription_grants WHERE granted_at IS NULL AND window_start <= $1
			ORDER BY window_start, id LIMIT $2`, s.now(), planGrantBatch)
		if err != nil {
			return granted, err
		}
		var ids []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return granted, err
			}
			ids = append(ids, id)
		}
		rows.Close()
		progress := false
		for _, id := range ids {
			ok, err := s.grantOne(ctx, id)
			if err != nil {
				log.Printf("plan grant %d failed: %v", id, err)
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			if ok {
				granted++
				progress = true
			}
		}
		if len(ids) < planGrantBatch || !progress {
			break
		}
	}
	return granted, firstErr
}

func (s *SubscriptionService) grantOne(ctx context.Context, id int64) (bool, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	ok, err := s.grantRowTx(ctx, tx, id, nil)
	if err != nil {
		return false, err
	}
	return ok, tx.Commit(ctx)
}

// SendExpiryReminders notifies users whose last purchase ends within 3 days. Each
// purchase is reminded once; users with a queued purchase are not reminded.
func (s *SubscriptionService) SendExpiryReminders(ctx context.Context) (int, error) {
	now := s.now()
	rows, err := s.db.Query(ctx, `
		SELECT p.id FROM subscription_purchases p
		WHERE p.reminded_at IS NULL AND p.ends_at > $1 AND p.ends_at <= $2
		  AND NOT EXISTS (SELECT 1 FROM subscription_purchases q WHERE q.user_id = p.user_id AND q.ends_at > p.ends_at)
		ORDER BY p.ends_at LIMIT 500`, now, now.Add(planReminderLead))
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
	sent := 0
	var firstErr error
	for _, id := range ids {
		ok, err := s.remindOne(ctx, id, now)
		if err != nil {
			log.Printf("plan expiry reminder %d failed: %v", id, err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if ok {
			sent++
		}
	}
	return sent, firstErr
}

func (s *SubscriptionService) remindOne(ctx context.Context, id int64, now time.Time) (bool, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	var userID int64
	var planName string
	var endsAt time.Time
	err = tx.QueryRow(ctx, `
		UPDATE subscription_purchases p SET reminded_at=$2
		FROM subscription_plans sp
		WHERE p.id=$1 AND p.reminded_at IS NULL AND sp.id = p.plan_id
		  AND NOT EXISTS (SELECT 1 FROM subscription_purchases q WHERE q.user_id = p.user_id AND q.ends_at > p.ends_at)
		RETURNING p.user_id, sp.name, p.ends_at`, id, now).Scan(&userID, &planName, &endsAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	// The content is data the client formats in the user's language and time zone.
	content, _ := json.Marshal(map[string]string{"plan": planName, "ends_at": endsAt.UTC().Format(time.RFC3339)})
	if _, err := tx.Exec(ctx, `INSERT INTO notifications (user_id, title, content, type) VALUES ($1,$2,$3,$4)`,
		userID, "套餐即将到期", string(content), NotificationPlanExpiring); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}

// ---------------------------------------------------------------------------
// Admin
// ---------------------------------------------------------------------------

type PlanOrderDTO struct {
	OrderNo   string     `json:"order_no"`
	OrderType string     `json:"order_type"`
	Channel   string     `json:"channel"`
	Amount    float64    `json:"amount"`
	Currency  string     `json:"currency"`
	Status    string     `json:"status"`
	PaidAt    *time.Time `json:"paid_at"`
	CreatedAt time.Time  `json:"created_at"`
}

// fillPaidTotals sets PaidTotal on each purchase: Amount, which stays the payment that
// created it, plus its paid upgrade orders.
func (s *SubscriptionService) fillPaidTotals(ctx context.Context, items []PlanPurchaseDTO) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]int64, len(items))
	users := make([]int64, len(items))
	for i, p := range items {
		ids[i], users[i] = p.ID, p.UserID
		items[i].PaidTotal = p.Amount
	}
	rows, err := s.db.Query(ctx, `
		SELECT subscription_purchase_id, SUM(amount)::float8 FROM orders
		WHERE user_id = ANY($1) AND subscription_purchase_id = ANY($2) AND order_type=$3 AND status='paid'
		GROUP BY subscription_purchase_id`, users, ids, OrderTypePlanUpgrade)
	if err != nil {
		return err
	}
	defer rows.Close()
	upgrades := map[int64]float64{}
	for rows.Next() {
		var id int64
		var sum float64
		if err := rows.Scan(&id, &sum); err != nil {
			return err
		}
		upgrades[id] = sum
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range items {
		if extra, ok := upgrades[items[i].ID]; ok {
			items[i].PaidTotal = roundToCurrency(items[i].Amount+extra, items[i].Currency)
		}
	}
	return nil
}

type PurchaseDetailDTO struct {
	Purchase PlanPurchaseDTO `json:"purchase"`
	Grants   []PlanGrantDTO  `json:"grants"`
	Orders   []PlanOrderDTO  `json:"orders"`
}

// ListPurchases lists purchases for the admin, newest first. status is active, queued or
// ended (empty for all); search matches the user's public id, nickname or the order number.
func (s *SubscriptionService) ListPurchases(ctx context.Context, status, search string, page, pageSize int) ([]PlanPurchaseDTO, int, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	now := s.now()
	args := []any{now}
	conditions := []string{}
	switch status {
	case PurchaseActive:
		conditions = append(conditions, "p.starts_at <= $1 AND p.ends_at > $1")
	case PurchaseQueued:
		conditions = append(conditions, "p.starts_at > $1")
	case PurchaseEnded:
		conditions = append(conditions, "p.ends_at <= $1")
	case "":
		conditions = append(conditions, "$1::timestamptz IS NOT NULL")
	default:
		return nil, 0, errors.New("未知的状态")
	}
	if search = strings.TrimSpace(search); search != "" {
		args = append(args, "%"+search+"%")
		conditions = append(conditions, fmt.Sprintf("(u.public_id ILIKE $%d OR COALESCE(u.nickname,'') ILIKE $%d OR p.order_no ILIKE $%d)", len(args), len(args), len(args)))
	}
	where := " WHERE " + strings.Join(conditions, " AND ")
	var total int
	if err := s.db.QueryRow(ctx, `SELECT COUNT(*)`+purchaseFrom+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, pageSize, (page-1)*pageSize)
	rows, err := s.db.Query(ctx, `SELECT `+purchaseColumns+purchaseFrom+where+
		fmt.Sprintf(` ORDER BY p.created_at DESC, p.id DESC LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	items, err := collectPurchases(rows, now)
	if err != nil {
		return nil, 0, err
	}
	return items, total, s.fillPaidTotals(ctx, items)
}

// PurchaseDetail returns a purchase with its monthly grants and payment orders.
func (s *SubscriptionService) PurchaseDetail(ctx context.Context, publicID string) (*PurchaseDetailDTO, error) {
	now := s.now()
	purchase, err := scanPurchase(s.db.QueryRow(ctx, `SELECT `+purchaseColumns+purchaseFrom+` WHERE p.public_id=$1`, strings.TrimSpace(publicID)), now)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errors.New("购买记录不存在")
	}
	if err != nil {
		return nil, err
	}
	single := []PlanPurchaseDTO{purchase}
	if err := s.fillPaidTotals(ctx, single); err != nil {
		return nil, err
	}
	out := &PurchaseDetailDTO{Purchase: single[0], Orders: []PlanOrderDTO{}}
	rows, err := s.db.Query(ctx, `SELECT `+grantColumns+grantFrom+` WHERE g.purchase_id=$1 ORDER BY g.month_index, g.kind, g.id`, purchase.ID)
	if err != nil {
		return nil, err
	}
	if out.Grants, err = collectGrants(rows); err != nil {
		return nil, err
	}
	rows, err = s.db.Query(ctx, `
		SELECT order_no, order_type, channel, amount::float8, currency, status, paid_at, created_at
		FROM orders WHERE order_no=$1 OR subscription_purchase_id=$2 ORDER BY created_at, id`, purchase.OrderNo, purchase.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var o PlanOrderDTO
		if err := rows.Scan(&o.OrderNo, &o.OrderType, &o.Channel, &o.Amount, &o.Currency, &o.Status, &o.PaidAt, &o.CreatedAt); err != nil {
			return nil, err
		}
		out.Orders = append(out.Orders, o)
	}
	return out, rows.Err()
}
