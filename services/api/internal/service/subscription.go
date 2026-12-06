package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/starai/api/internal/billing"
)

// Subscription statuses mirrored from Stripe.
const (
	SubIncomplete = "incomplete"
	SubActive     = "active"
	SubSuspended  = "suspended"
	SubCanceled   = "canceled"
	SubExpired    = "expired"
)

var (
	ErrSubscriptionExists   = errors.New("你已有订阅，请前往「我的订阅」升级或变更套餐")
	ErrNoSubscription       = errors.New("当前没有订阅")
	ErrPlanUnavailable      = errors.New("套餐不存在或已下架")
	ErrCurrencyLocked       = errors.New("你的账户已使用其他币种付款，只能选择该币种")
	ErrUpgradePaymentFailed = errors.New("补差价扣款未成功，套餐未变更")
	ErrSubscriptionNotReady = errors.New("订阅当前状态不支持此操作")
)

const checkoutLifetime = 30 * time.Minute

// SubscriptionService manages subscription plans and the subscription lifecycle. Stripe
// is the source of truth for billing; credits are granted through the ledger only when
// an invoice is paid, so every path is idempotent per grant key.
type SubscriptionService struct {
	db      *pgxpool.Pool
	billing *billing.Service
	payment *PaymentService
	stripe  StripeBilling
	siteURL string
	now     func() time.Time
}

func NewSubscriptionService(db *pgxpool.Pool, billingSvc *billing.Service, payment *PaymentService, siteURL string) *SubscriptionService {
	return &SubscriptionService{
		db: db, billing: billingSvc, payment: payment,
		stripe:  stripeHTTP{payment: payment},
		siteURL: strings.TrimRight(siteURL, "/"),
		now:     time.Now,
	}
}

// ---------------------------------------------------------------------------
// Plans
// ---------------------------------------------------------------------------

type PlanPriceDTO struct {
	Currency      string  `json:"currency"`
	StripePriceID string  `json:"stripe_price_id,omitempty"`
	UnitAmount    float64 `json:"unit_amount"`
	TaxBehavior   string  `json:"tax_behavior,omitempty"`
}

type PlanDTO struct {
	ID             int64          `json:"-"`
	Code           string         `json:"code"`
	Name           string         `json:"name"`
	Description    string         `json:"description"`
	TierRank       int            `json:"tier_rank"`
	Interval       string         `json:"interval"`
	MonthlyCredits float64        `json:"monthly_credits"`
	IsEnabled      bool           `json:"is_enabled"`
	SortOrder      int            `json:"sort_order"`
	Prices         []PlanPriceDTO `json:"prices"`
}

func (p PlanDTO) price(currency string) (PlanPriceDTO, bool) {
	for _, price := range p.Prices {
		if price.Currency == currency {
			return price, true
		}
	}
	return PlanPriceDTO{}, false
}

type PlanInput struct {
	Code           string            `json:"code"`
	Name           string            `json:"name"`
	Description    string            `json:"description"`
	TierRank       int               `json:"tier_rank"`
	Interval       string            `json:"interval"`
	MonthlyCredits float64           `json:"monthly_credits"`
	IsEnabled      bool              `json:"is_enabled"`
	SortOrder      int               `json:"sort_order"`
	StripePrices   map[string]string `json:"stripe_prices"`
}

func (s *SubscriptionService) ListPlans(ctx context.Context, includeDisabled bool, includeStripeIDs bool) ([]PlanDTO, error) {
	query := `SELECT id, code, name, description, tier_rank, billing_interval, monthly_credits::float8, is_enabled, sort_order
		FROM subscription_plans`
	if !includeDisabled {
		query += ` WHERE is_enabled`
	}
	query += ` ORDER BY sort_order, tier_rank, id`
	rows, err := s.db.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	plans := []PlanDTO{}
	index := map[int64]int{}
	for rows.Next() {
		var p PlanDTO
		if err := rows.Scan(&p.ID, &p.Code, &p.Name, &p.Description, &p.TierRank, &p.Interval, &p.MonthlyCredits, &p.IsEnabled, &p.SortOrder); err != nil {
			rows.Close()
			return nil, err
		}
		p.Prices = []PlanPriceDTO{}
		index[p.ID] = len(plans)
		plans = append(plans, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	priceRows, err := s.db.Query(ctx, `SELECT plan_id, currency, stripe_price_id, unit_amount::float8, tax_behavior FROM subscription_plan_prices WHERE is_current ORDER BY currency`)
	if err != nil {
		return nil, err
	}
	defer priceRows.Close()
	for priceRows.Next() {
		var planID int64
		var price PlanPriceDTO
		if err := priceRows.Scan(&planID, &price.Currency, &price.StripePriceID, &price.UnitAmount, &price.TaxBehavior); err != nil {
			return nil, err
		}
		if i, ok := index[planID]; ok {
			if !includeStripeIDs {
				price.StripePriceID = ""
			}
			plans[i].Prices = append(plans[i].Prices, price)
		}
	}
	return plans, priceRows.Err()
}

func (s *SubscriptionService) planByID(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, id int64) (PlanDTO, error) {
	var p PlanDTO
	err := q.QueryRow(ctx, `SELECT id, code, name, description, tier_rank, billing_interval, monthly_credits::float8, is_enabled, sort_order
		FROM subscription_plans WHERE id=$1`, id).
		Scan(&p.ID, &p.Code, &p.Name, &p.Description, &p.TierRank, &p.Interval, &p.MonthlyCredits, &p.IsEnabled, &p.SortOrder)
	if err != nil {
		return p, err
	}
	return p, s.loadPrices(ctx, q, &p)
}

func (s *SubscriptionService) planByCode(ctx context.Context, code string) (PlanDTO, error) {
	var id int64
	if err := s.db.QueryRow(ctx, `SELECT id FROM subscription_plans WHERE code=$1`, strings.TrimSpace(code)).Scan(&id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PlanDTO{}, ErrPlanUnavailable
		}
		return PlanDTO{}, err
	}
	return s.planByID(ctx, s.db, id)
}

func (s *SubscriptionService) planByPrice(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, priceID string) (PlanDTO, error) {
	var id int64
	if err := q.QueryRow(ctx, `SELECT plan_id FROM subscription_plan_prices WHERE stripe_price_id=$1`, priceID).Scan(&id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return PlanDTO{}, fmt.Errorf("Stripe 价格 %s 未关联任何套餐", priceID)
		}
		return PlanDTO{}, err
	}
	return s.planByID(ctx, q, id)
}

func (s *SubscriptionService) loadPrices(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, p *PlanDTO) error {
	var raw []byte
	if err := q.QueryRow(ctx, `
		SELECT COALESCE(json_agg(json_build_object('currency',currency,'stripe_price_id',stripe_price_id,'unit_amount',unit_amount,'tax_behavior',tax_behavior) ORDER BY currency),'[]')
		FROM subscription_plan_prices WHERE plan_id=$1 AND is_current`, p.ID).Scan(&raw); err != nil {
		return err
	}
	p.Prices = []PlanPriceDTO{}
	return json.Unmarshal(raw, &p.Prices)
}

// UpsertPlan creates or updates a plan. Each Stripe price is checked against Stripe:
// it must exist, be active, be recurring with the plan's interval and match the currency.
// Changing monthly credits only affects later grants.
func (s *SubscriptionService) UpsertPlan(ctx context.Context, in PlanInput) (PlanDTO, error) {
	in.Code = strings.TrimSpace(in.Code)
	in.Name = strings.TrimSpace(in.Name)
	if in.Code == "" || in.Name == "" {
		return PlanDTO{}, errors.New("套餐编码和名称不能为空")
	}
	if in.Interval != "month" && in.Interval != "year" {
		return PlanDTO{}, errors.New("计费周期只能是 month 或 year")
	}
	if !(in.MonthlyCredits > 0) || math.IsInf(in.MonthlyCredits, 0) {
		return PlanDTO{}, errors.New("每月算力必须大于 0")
	}
	type checkedPrice struct {
		currency string
		price    StripePrice
	}
	var prices []checkedPrice
	for currency, priceID := range in.StripePrices {
		currency = strings.ToUpper(strings.TrimSpace(currency))
		priceID = strings.TrimSpace(priceID)
		if priceID == "" {
			continue
		}
		if currency != "JPY" && currency != "USD" {
			return PlanDTO{}, fmt.Errorf("不支持的币种 %s", currency)
		}
		price, err := s.stripe.GetPrice(ctx, priceID)
		if err != nil {
			return PlanDTO{}, fmt.Errorf("%s 价格校验失败：%w", currency, err)
		}
		switch {
		case !price.Active:
			return PlanDTO{}, fmt.Errorf("%s 价格 %s 已停用", currency, priceID)
		case price.Type != "recurring" || price.Interval == "":
			return PlanDTO{}, fmt.Errorf("%s 价格 %s 不是循环计费价格", currency, priceID)
		case price.Currency != currency:
			return PlanDTO{}, fmt.Errorf("%s 价格 %s 的币种是 %s", currency, priceID, price.Currency)
		case price.Interval != in.Interval:
			return PlanDTO{}, fmt.Errorf("%s 价格 %s 的计费周期是 %s，与套餐不一致", currency, priceID, price.Interval)
		}
		prices = append(prices, checkedPrice{currency: currency, price: price})
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return PlanDTO{}, err
	}
	defer tx.Rollback(ctx)
	var id int64
	err = tx.QueryRow(ctx, `
		INSERT INTO subscription_plans (code, name, description, tier_rank, billing_interval, monthly_credits, is_enabled, sort_order)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (code) DO UPDATE SET name=EXCLUDED.name, description=EXCLUDED.description, tier_rank=EXCLUDED.tier_rank,
		  billing_interval=EXCLUDED.billing_interval, monthly_credits=EXCLUDED.monthly_credits, is_enabled=EXCLUDED.is_enabled,
		  sort_order=EXCLUDED.sort_order, updated_at=now()
		RETURNING id`, in.Code, in.Name, strings.TrimSpace(in.Description), in.TierRank, in.Interval, in.MonthlyCredits, in.IsEnabled, in.SortOrder).Scan(&id)
	if err != nil {
		return PlanDTO{}, err
	}
	// A replaced or removed price stays as history (is_current=false): existing subscribers
	// keep renewing on it and their invoices must still map to this plan.
	keep := []string{}
	for _, p := range prices {
		amount, err := stripeMajorAmount(p.price.UnitAmount, p.currency)
		if err != nil {
			return PlanDTO{}, err
		}
		var owner int64
		err = tx.QueryRow(ctx, `SELECT plan_id FROM subscription_plan_prices WHERE stripe_price_id=$1`, p.price.ID).Scan(&owner)
		switch {
		case err == nil && owner != id:
			return PlanDTO{}, fmt.Errorf("Stripe 价格 %s 已被其他套餐使用", p.price.ID)
		case err == nil:
			if _, err = tx.Exec(ctx, `UPDATE subscription_plan_prices SET is_current=false, updated_at=now()
				WHERE plan_id=$1 AND currency=$2 AND is_current AND stripe_price_id<>$3`, id, p.currency, p.price.ID); err != nil {
				return PlanDTO{}, err
			}
			if _, err = tx.Exec(ctx, `UPDATE subscription_plan_prices SET is_current=true, currency=$2, unit_amount=$3, tax_behavior=$4, updated_at=now()
				WHERE stripe_price_id=$1`, p.price.ID, p.currency, amount, p.price.TaxBehavior); err != nil {
				return PlanDTO{}, err
			}
		case errors.Is(err, pgx.ErrNoRows):
			if _, err = tx.Exec(ctx, `UPDATE subscription_plan_prices SET is_current=false, updated_at=now()
				WHERE plan_id=$1 AND currency=$2 AND is_current`, id, p.currency); err != nil {
				return PlanDTO{}, err
			}
			if _, err = tx.Exec(ctx, `INSERT INTO subscription_plan_prices (plan_id, currency, stripe_price_id, unit_amount, tax_behavior)
				VALUES ($1,$2,$3,$4,$5)`, id, p.currency, p.price.ID, amount, p.price.TaxBehavior); err != nil {
				return PlanDTO{}, err
			}
		default:
			return PlanDTO{}, err
		}
		keep = append(keep, p.currency)
	}
	if _, err = tx.Exec(ctx, `UPDATE subscription_plan_prices SET is_current=false, updated_at=now()
		WHERE plan_id=$1 AND is_current AND NOT (currency = ANY($2))`, id, keep); err != nil {
		return PlanDTO{}, err
	}
	plan, err := s.planByID(ctx, tx, id)
	if err != nil {
		return PlanDTO{}, err
	}
	return plan, tx.Commit(ctx)
}

// ---------------------------------------------------------------------------
// Subscriptions: reading
// ---------------------------------------------------------------------------

type SubscriptionGrantDTO struct {
	Kind        string    `json:"kind"`
	Credits     float64   `json:"credits"`
	PlanName    string    `json:"plan_name"`
	WindowStart time.Time `json:"window_start"`
	WindowEnd   time.Time `json:"window_end"`
	CreatedAt   time.Time `json:"created_at"`
}

type SubscriptionDTO struct {
	ID                 int64                  `json:"-"`
	UserID             int64                  `json:"-"`
	PublicID           string                 `json:"public_id"`
	Status             string                 `json:"status"`
	Currency           string                 `json:"currency"`
	Plan               PlanDTO                `json:"plan"`
	PendingPlan        *PlanDTO               `json:"pending_plan,omitempty"`
	CurrentPeriodStart *time.Time             `json:"current_period_start"`
	CurrentPeriodEnd   *time.Time             `json:"current_period_end"`
	CancelAtPeriodEnd  bool                   `json:"cancel_at_period_end"`
	NextChargeAmount   *float64               `json:"next_charge_amount,omitempty"`
	DisputeFlag        bool                   `json:"dispute_flag"`
	DisputeNote        string                 `json:"dispute_note,omitempty"`
	StripeCustomerID   string                 `json:"stripe_customer_id,omitempty"`
	StripeSubscription string                 `json:"stripe_subscription_id,omitempty"`
	CreatedAt          time.Time              `json:"created_at"`
	EndedAt            *time.Time             `json:"ended_at,omitempty"`
	Grants             []SubscriptionGrantDTO `json:"grants"`
	UserPublicID       string                 `json:"user_public_id,omitempty"`
	UserNickname       string                 `json:"user_nickname,omitempty"`

	planID         int64
	pendingPlanID  *int64
	stripeSubID    string
	stripeSchedule string
	stripePriceID  string
}

const subscriptionColumns = `s.id, s.user_id, s.public_id, s.status, s.currency, s.plan_id, s.pending_plan_id,
	s.current_period_start, s.current_period_end, s.cancel_at_period_end, s.dispute_flag, s.dispute_note,
	s.stripe_customer_id, COALESCE(s.stripe_subscription_id,''), COALESCE(s.stripe_schedule_id,''), COALESCE(s.stripe_price_id,''), s.created_at, s.ended_at,
	COALESCE(u.public_id,''), COALESCE(u.nickname,'')`

func scanSubscription(row pgx.Row) (SubscriptionDTO, error) {
	var d SubscriptionDTO
	err := row.Scan(&d.ID, &d.UserID, &d.PublicID, &d.Status, &d.Currency, &d.planID, &d.pendingPlanID,
		&d.CurrentPeriodStart, &d.CurrentPeriodEnd, &d.CancelAtPeriodEnd, &d.DisputeFlag, &d.DisputeNote,
		&d.StripeCustomerID, &d.stripeSubID, &d.stripeSchedule, &d.stripePriceID, &d.CreatedAt, &d.EndedAt, &d.UserPublicID, &d.UserNickname)
	d.StripeSubscription = d.stripeSubID
	return d, err
}

func (s *SubscriptionService) hydrate(ctx context.Context, d *SubscriptionDTO) error {
	plan, err := s.planByID(ctx, s.db, d.planID)
	if err != nil {
		return err
	}
	d.Plan = plan
	next := plan
	if d.pendingPlanID != nil {
		pending, err := s.planByID(ctx, s.db, *d.pendingPlanID)
		if err != nil {
			return err
		}
		d.PendingPlan = &pending
		next = pending
	}
	if (d.Status == SubActive || d.Status == SubSuspended) && !d.CancelAtPeriodEnd {
		// Without a pending change the renewal uses the price the subscription is on, which
		// can be an older price after the plan was repriced.
		var amount float64
		found := false
		if d.pendingPlanID == nil && d.stripePriceID != "" {
			found = s.db.QueryRow(ctx, `SELECT unit_amount::float8 FROM subscription_plan_prices WHERE stripe_price_id=$1`, d.stripePriceID).Scan(&amount) == nil
		}
		if !found {
			if price, ok := next.price(d.Currency); ok {
				amount, found = price.UnitAmount, true
			}
		}
		if found {
			d.NextChargeAmount = &amount
		}
	}
	rows, err := s.db.Query(ctx, `
		SELECT g.kind, g.credits::float8, p.name, g.window_start, g.window_end, g.created_at
		FROM subscription_grants g JOIN subscription_plans p ON p.id=g.plan_id
		WHERE g.subscription_id=$1 ORDER BY g.window_start DESC, g.id DESC LIMIT 50`, d.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	d.Grants = []SubscriptionGrantDTO{}
	for rows.Next() {
		var g SubscriptionGrantDTO
		if err := rows.Scan(&g.Kind, &g.Credits, &g.PlanName, &g.WindowStart, &g.WindowEnd, &g.CreatedAt); err != nil {
			return err
		}
		d.Grants = append(d.Grants, g)
	}
	return rows.Err()
}

func (s *SubscriptionService) openSubscription(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, userID int64, forUpdate bool) (SubscriptionDTO, error) {
	query := `SELECT ` + subscriptionColumns + ` FROM subscriptions s JOIN users u ON u.id=s.user_id
		WHERE s.user_id=$1 AND s.status IN ('incomplete','active','suspended','canceled')`
	if forUpdate {
		query += ` FOR UPDATE OF s`
	}
	d, err := scanSubscription(q.QueryRow(ctx, query, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return d, ErrNoSubscription
	}
	return d, err
}

// MySubscription returns the user's open subscription, or the most recent ended one.
func (s *SubscriptionService) MySubscription(ctx context.Context, userID int64) (*SubscriptionDTO, error) {
	d, err := scanSubscription(s.db.QueryRow(ctx, `SELECT `+subscriptionColumns+` FROM subscriptions s JOIN users u ON u.id=s.user_id
		WHERE s.user_id=$1 AND s.status <> 'incomplete'
		ORDER BY CASE WHEN s.status IN ('active','suspended','canceled') THEN 0 ELSE 1 END, s.id DESC LIMIT 1`, userID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := s.hydrate(ctx, &d); err != nil {
		return nil, err
	}
	d.StripeCustomerID, d.StripeSubscription = "", ""
	return &d, nil
}

// LockedCurrency returns the currency the user has already paid a subscription in, if any.
// Stripe fixes a customer's currency after the first payment.
func (s *SubscriptionService) LockedCurrency(ctx context.Context, userID int64) (string, error) {
	var currency string
	err := s.db.QueryRow(ctx, `
		SELECT s.currency FROM subscriptions s
		WHERE s.user_id=$1 AND EXISTS (SELECT 1 FROM subscription_grants g WHERE g.subscription_id=s.id)
		ORDER BY s.id DESC LIMIT 1`, userID).Scan(&currency)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return currency, err
}

type PricingDTO struct {
	Plans          []PlanDTO `json:"plans"`
	LockedCurrency string    `json:"locked_currency"`
	HasOpen        bool      `json:"has_open_subscription"`
}

func (s *SubscriptionService) Pricing(ctx context.Context, userID int64) (PricingDTO, error) {
	plans, err := s.ListPlans(ctx, false, false)
	if err != nil {
		return PricingDTO{}, err
	}
	out := PricingDTO{Plans: plans}
	if userID > 0 {
		if out.LockedCurrency, err = s.LockedCurrency(ctx, userID); err != nil {
			return out, err
		}
		if _, err := s.openSubscription(ctx, s.db, userID, false); err == nil {
			out.HasOpen = true
		} else if !errors.Is(err, ErrNoSubscription) {
			return out, err
		}
	}
	return out, nil
}

func (s *SubscriptionService) ListSubscriptions(ctx context.Context, status string, page, pageSize int) ([]SubscriptionDTO, int, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}
	where := `TRUE`
	args := []any{}
	if status != "" {
		args = append(args, status)
		where = `s.status=$1`
	}
	var total int
	if err := s.db.QueryRow(ctx, `SELECT COUNT(*) FROM subscriptions s WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, pageSize, (page-1)*pageSize)
	rows, err := s.db.Query(ctx, fmt.Sprintf(`SELECT `+subscriptionColumns+` FROM subscriptions s JOIN users u ON u.id=s.user_id
		WHERE %s ORDER BY s.id DESC LIMIT $%d OFFSET $%d`, where, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	var items []SubscriptionDTO
	for rows.Next() {
		d, err := scanSubscription(rows)
		if err != nil {
			rows.Close()
			return nil, 0, err
		}
		items = append(items, d)
	}
	rows.Close()
	for i := range items {
		if err := s.hydrate(ctx, &items[i]); err != nil {
			return nil, 0, err
		}
	}
	if items == nil {
		items = []SubscriptionDTO{}
	}
	return items, total, rows.Err()
}

type StripeEventDTO struct {
	EventID     string     `json:"event_id"`
	Type        string     `json:"type"`
	Result      string     `json:"result"`
	Error       string     `json:"error,omitempty"`
	ReceivedAt  time.Time  `json:"received_at"`
	ProcessedAt *time.Time `json:"processed_at,omitempty"`
}

func (s *SubscriptionService) AdminSubscription(ctx context.Context, publicID string) (*SubscriptionDTO, []StripeEventDTO, error) {
	d, err := scanSubscription(s.db.QueryRow(ctx, `SELECT `+subscriptionColumns+` FROM subscriptions s JOIN users u ON u.id=s.user_id WHERE s.public_id=$1`, publicID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, ErrNoSubscription
	}
	if err != nil {
		return nil, nil, err
	}
	if err := s.hydrate(ctx, &d); err != nil {
		return nil, nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT event_id, type, result, error, received_at, processed_at FROM stripe_events
		WHERE subscription_id=$1 ORDER BY id DESC LIMIT 100`, d.ID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	events := []StripeEventDTO{}
	for rows.Next() {
		var e StripeEventDTO
		if err := rows.Scan(&e.EventID, &e.Type, &e.Result, &e.Error, &e.ReceivedAt, &e.ProcessedAt); err != nil {
			return nil, nil, err
		}
		events = append(events, e)
	}
	return &d, events, rows.Err()
}

// ---------------------------------------------------------------------------
// Checkout
// ---------------------------------------------------------------------------

type CheckoutResult struct {
	CheckoutURL string `json:"checkout_url"`
	PublicID    string `json:"subscription_id"`
}

func newSubscriptionPublicID() string {
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	return "sub_" + hex.EncodeToString(b)
}

// expireStaleCheckouts closes checkouts the user abandoned, so they do not block a new one.
func (s *SubscriptionService) expireStaleCheckouts(ctx context.Context, userID int64) error {
	_, err := s.db.Exec(ctx, `
		UPDATE subscriptions SET status='expired', ended_at=now(), updated_at=now()
		WHERE status='incomplete' AND checkout_expires_at IS NOT NULL AND checkout_expires_at < $2
		  AND ($1::bigint = 0 OR user_id=$1::bigint)`, userID, s.now())
	return err
}

// returnBase is the site address used in Stripe return URLs: BASE_URL when configured,
// otherwise the origin the request came from.
func (s *SubscriptionService) returnBase(fallback string) (string, error) {
	base := s.siteURL
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(fallback), "/")
	}
	if !validHTTPURL(base) {
		return "", errors.New("站点地址未配置（BASE_URL），无法生成支付返回地址")
	}
	return base, nil
}

// StartCheckout creates the pending subscription and a Stripe Checkout session for it.
// fallbackBase is used for return URLs when BASE_URL is not configured.
func (s *SubscriptionService) StartCheckout(ctx context.Context, userID int64, planCode, currency, fallbackBase string) (*CheckoutResult, error) {
	base, err := s.returnBase(fallbackBase)
	if err != nil {
		return nil, err
	}
	currency = strings.ToUpper(strings.TrimSpace(currency))
	plan, err := s.planByCode(ctx, planCode)
	if err != nil {
		return nil, err
	}
	if !plan.IsEnabled {
		return nil, ErrPlanUnavailable
	}
	if currency != "JPY" && currency != "USD" {
		return nil, fmt.Errorf("不支持的币种 %s", currency)
	}
	price, ok := plan.price(currency)
	if !ok {
		return nil, fmt.Errorf("该套餐暂不支持 %s 支付", currency)
	}
	locked, err := s.LockedCurrency(ctx, userID)
	if err != nil {
		return nil, err
	}
	if locked != "" && locked != currency {
		return nil, ErrCurrencyLocked
	}
	if err := s.expireStaleCheckouts(ctx, userID); err != nil {
		return nil, err
	}
	if existing, err := s.openSubscription(ctx, s.db, userID, false); err == nil {
		if existing.Status == SubIncomplete {
			return nil, errors.New("你有一笔订阅正在结账中，请完成支付或稍后再试")
		}
		return nil, ErrSubscriptionExists
	} else if !errors.Is(err, ErrNoSubscription) {
		return nil, err
	}
	customerID, err := s.ensureCustomer(ctx, userID)
	if err != nil {
		return nil, err
	}
	publicID := newSubscriptionPublicID()
	expires := s.now().Add(checkoutLifetime)
	var subID int64
	err = s.db.QueryRow(ctx, `
		INSERT INTO subscriptions (public_id, user_id, plan_id, currency, status, stripe_customer_id, checkout_expires_at)
		VALUES ($1,$2,$3,$4,'incomplete',$5,$6) RETURNING id`, publicID, userID, plan.ID, currency, customerID, expires).Scan(&subID)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, ErrSubscriptionExists
		}
		return nil, err
	}
	url, sessionID, err := s.stripe.CreateSubscriptionCheckout(ctx, StripeCheckoutInput{
		CustomerID:     customerID,
		PriceID:        price.StripePriceID,
		ClientRef:      publicID,
		SuccessURL:     base + "/app/subscription?checkout=success",
		CancelURL:      base + "/app/plans?checkout=cancel",
		ExpiresAt:      expires,
		IdempotencyKey: "subscription-checkout-" + publicID,
		Metadata:       map[string]string{"subscription_public_id": publicID},
	})
	if err != nil {
		_, _ = s.db.Exec(ctx, `UPDATE subscriptions SET status='expired', ended_at=now(), updated_at=now() WHERE id=$1`, subID)
		return nil, err
	}
	if _, err = s.db.Exec(ctx, `UPDATE subscriptions SET checkout_session_id=$1, updated_at=now() WHERE id=$2`, sessionID, subID); err != nil {
		return nil, err
	}
	return &CheckoutResult{CheckoutURL: url, PublicID: publicID}, nil
}

func (s *SubscriptionService) ensureCustomer(ctx context.Context, userID int64) (string, error) {
	var customerID, publicID, email string
	if err := s.db.QueryRow(ctx, `SELECT COALESCE(u.stripe_customer_id,''), u.public_id,
		  COALESCE((SELECT a.identifier FROM auth_identities a WHERE a.user_id=u.id AND a.provider='email' ORDER BY a.id LIMIT 1),'')
		FROM users u WHERE u.id=$1`, userID).
		Scan(&customerID, &publicID, &email); err != nil {
		return "", err
	}
	if customerID != "" {
		return customerID, nil
	}
	customerID, err := s.stripe.CreateCustomer(ctx, email, publicID)
	if err != nil {
		return "", err
	}
	tag, err := s.db.Exec(ctx, `UPDATE users SET stripe_customer_id=$1 WHERE id=$2 AND stripe_customer_id IS NULL`, customerID, userID)
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() == 0 {
		// A concurrent request stored a customer first; use that one.
		if err := s.db.QueryRow(ctx, `SELECT stripe_customer_id FROM users WHERE id=$1`, userID).Scan(&customerID); err != nil {
			return "", err
		}
	}
	return customerID, nil
}

// ---------------------------------------------------------------------------
// Grants
// ---------------------------------------------------------------------------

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

// monthlyWindow returns the k-th (1-based) monthly window of a period starting at start.
func monthlyWindow(start, periodEnd time.Time, k int) (time.Time, time.Time) {
	from := addMonthsClamped(start, k-1)
	to := addMonthsClamped(start, k)
	if !periodEnd.IsZero() && to.After(periodEnd) {
		to = periodEnd
	}
	return from, to
}

func (s *SubscriptionService) grantTx(ctx context.Context, tx pgx.Tx, sub SubscriptionDTO, plan PlanDTO, kind, key, invoiceID string, credits float64, from, to time.Time) (bool, error) {
	if credits <= 0 {
		return false, nil
	}
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM subscription_grants WHERE grant_key=$1)`, key).Scan(&exists); err != nil || exists {
		return false, err
	}
	txType, remark := "subscription_grant", "订阅算力发放："+plan.Name
	if kind == "upgrade" {
		txType, remark = "subscription_upgrade", "订阅升级补发："+plan.Name
	}
	expires := to
	res, err := billing.GrantTx(ctx, tx, billing.GrantInput{
		UserID: sub.UserID, Amount: credits, Source: billing.SourceSubscription, ExpiresAt: &expires,
		GrantKey: "sub:" + key, TxType: txType, RefType: "subscription", RefID: sub.PublicID, Remark: remark,
	})
	if err != nil {
		return false, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO subscription_grants (subscription_id, grant_key, kind, plan_id, credits, window_start, window_end, invoice_id, lot_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, sub.ID, key, kind, plan.ID, credits, from, to, invoiceID, res.LotID)
	return err == nil, err
}

// ---------------------------------------------------------------------------
// Syncing with Stripe
// ---------------------------------------------------------------------------

// localForStripe finds the local subscription for a Stripe subscription, linking it by the
// metadata set at checkout when the checkout event has not been processed yet.
func (s *SubscriptionService) localForStripe(ctx context.Context, stripeSub StripeSubscription) (int64, error) {
	var id int64
	err := s.db.QueryRow(ctx, `SELECT id FROM subscriptions WHERE stripe_subscription_id=$1`, stripeSub.ID).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	publicID := stripeSub.Metadata["subscription_public_id"]
	if publicID == "" {
		return 0, nil
	}
	err = s.db.QueryRow(ctx, `
		UPDATE subscriptions SET stripe_subscription_id=$1, updated_at=now()
		WHERE public_id=$2 AND (stripe_subscription_id IS NULL OR stripe_subscription_id=$1) RETURNING id`,
		stripeSub.ID, publicID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

func (s *SubscriptionService) lockSubscription(ctx context.Context, tx pgx.Tx, id int64) (SubscriptionDTO, error) {
	return scanSubscription(tx.QueryRow(ctx, `SELECT `+subscriptionColumns+` FROM subscriptions s JOIN users u ON u.id=s.user_id WHERE s.id=$1 FOR UPDATE OF s`, id))
}

// applyStripeState copies periods, cancellation and status from Stripe. Paid invoices,
// not this sync, move a subscription to active and grant credits.
func (s *SubscriptionService) applyStripeState(ctx context.Context, tx pgx.Tx, local SubscriptionDTO, stripeSub StripeSubscription) (string, error) {
	status := local.Status
	switch stripeSub.Status {
	case "active", "trialing":
		if local.Status != SubIncomplete {
			status = SubActive
			if stripeSub.CancelAtPeriodEnd {
				status = SubCanceled
			}
		}
	case "past_due", "unpaid", "paused":
		if local.Status != SubIncomplete {
			status = SubSuspended
		}
	case "canceled", "incomplete_expired":
		status = SubExpired
	}
	_, err := tx.Exec(ctx, `
		UPDATE subscriptions SET status=$1::varchar, current_period_start=$2, current_period_end=$3, cancel_at_period_end=$4,
		  stripe_schedule_id=NULLIF($5::varchar,''), ended_at=CASE WHEN $1::varchar='expired' THEN COALESCE(ended_at, now()) ELSE ended_at END,
		  pending_plan_id=CASE WHEN $5::varchar='' THEN NULL ELSE pending_plan_id END,
		  stripe_price_id=COALESCE(NULLIF($7::varchar,''), stripe_price_id),
		  updated_at=now()
		WHERE id=$6`,
		status, nullTime(stripeSub.CurrentPeriodStart), nullTime(stripeSub.CurrentPeriodEnd), stripeSub.CancelAtPeriodEnd,
		stripeSub.ScheduleID, local.ID, stripeSub.PriceID)
	return status, err
}

func nullTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// SyncStripeSubscription refreshes a subscription from Stripe, processes its latest paid
// invoice, and voids the remaining credits when it has ended.
func (s *SubscriptionService) SyncStripeSubscription(ctx context.Context, stripeSubID string) (int64, error) {
	stripeSub, err := s.stripe.GetSubscription(ctx, stripeSubID)
	if err != nil {
		return 0, err
	}
	id, err := s.localForStripe(ctx, stripeSub)
	if err != nil || id == 0 {
		return 0, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return id, err
	}
	defer tx.Rollback(ctx)
	local, err := s.lockSubscription(ctx, tx, id)
	if err != nil {
		return id, err
	}
	status, err := s.applyStripeState(ctx, tx, local, stripeSub)
	if err != nil {
		return id, err
	}
	if err = tx.Commit(ctx); err != nil {
		return id, err
	}
	if status == SubExpired {
		return id, s.voidRemainingCredits(ctx, id)
	}
	if stripeSub.LatestInvoiceID != "" {
		if _, err := s.processInvoice(ctx, stripeSub.LatestInvoiceID); err != nil {
			return id, err
		}
	}
	return id, s.grantDueMonthlyWindows(ctx, id)
}

func (s *SubscriptionService) voidRemainingCredits(ctx context.Context, subscriptionID int64) error {
	rows, err := s.db.Query(ctx, `
		SELECT g.lot_id FROM subscription_grants g JOIN credit_lots l ON l.id=g.lot_id
		WHERE g.subscription_id=$1 AND l.status='active'`, subscriptionID)
	if err != nil {
		return err
	}
	var lots []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		lots = append(lots, id)
	}
	rows.Close()
	for _, lot := range lots {
		if _, err := s.billing.VoidLot(ctx, lot, "订阅已结束"); err != nil {
			return err
		}
	}
	return rows.Err()
}

// processInvoice grants credits for a paid subscription invoice. It returns the local
// subscription id (0 when the invoice is not one of ours).
func (s *SubscriptionService) processInvoice(ctx context.Context, invoiceID string) (int64, error) {
	inv, err := s.stripe.GetInvoice(ctx, invoiceID)
	if err != nil {
		return 0, err
	}
	if !inv.Paid || inv.SubscriptionID == "" {
		return 0, nil
	}
	stripeSub, err := s.stripe.GetSubscription(ctx, inv.SubscriptionID)
	if err != nil {
		return 0, err
	}
	id, err := s.localForStripe(ctx, stripeSub)
	if err != nil || id == 0 {
		return id, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return id, err
	}
	defer tx.Rollback(ctx)
	local, err := s.lockSubscription(ctx, tx, id)
	if err != nil {
		return id, err
	}
	if _, err = s.applyStripeState(ctx, tx, local, stripeSub); err != nil {
		return id, err
	}
	switch inv.BillingReason {
	case "subscription_create", "subscription_cycle":
		if len(inv.PriceIDs) == 0 {
			return id, fmt.Errorf("账单 %s 没有订阅价格", inv.ID)
		}
		plan, err := s.planByPrice(ctx, tx, inv.PriceIDs[len(inv.PriceIDs)-1])
		if err != nil {
			return id, err
		}
		status := SubActive
		if stripeSub.CancelAtPeriodEnd {
			status = SubCanceled
		}
		if stripeSub.Status == "canceled" || stripeSub.Status == "incomplete_expired" {
			status = SubExpired
		}
		// A paid renewal ends any suspension and applies a scheduled downgrade.
		if _, err = tx.Exec(ctx, `
			UPDATE subscriptions SET plan_id=$1::bigint, status=$2,
			  pending_plan_id=CASE WHEN pending_plan_id=$1::bigint THEN NULL ELSE pending_plan_id END,
			  checkout_expires_at=NULL, updated_at=now()
			WHERE id=$3`, plan.ID, status, id); err != nil {
			return id, err
		}
		start, end := inv.PeriodStart, inv.PeriodEnd
		if start.IsZero() {
			start, end = stripeSub.CurrentPeriodStart, stripeSub.CurrentPeriodEnd
		}
		from, to := start, end
		if plan.Interval == "year" {
			from, to = monthlyWindow(start, end, 1)
		}
		if _, err = s.grantTx(ctx, tx, local, plan, "period", inv.ID+":m1", inv.ID, plan.MonthlyCredits, from, to); err != nil {
			return id, err
		}
	case "subscription_update":
		key := inv.ID + ":upgrade"
		var done bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM subscription_grants WHERE grant_key=$1)`, key).Scan(&done); err != nil || done {
			return id, err
		}
		newPlan, err := s.planByPrice(ctx, tx, stripeSub.PriceID)
		if err != nil {
			return id, err
		}
		oldPlan, err := s.planByID(ctx, tx, local.planID)
		if err != nil {
			return id, err
		}
		if newPlan.ID == oldPlan.ID {
			break
		}
		if _, err = tx.Exec(ctx, `UPDATE subscriptions SET plan_id=$1, pending_plan_id=NULL, updated_at=now() WHERE id=$2`, newPlan.ID, id); err != nil {
			return id, err
		}
		diff := newPlan.MonthlyCredits - oldPlan.MonthlyCredits
		if diff > 0 {
			windowEnd, err := s.currentWindowEnd(ctx, tx, id)
			if err != nil {
				return id, err
			}
			if windowEnd.After(s.now()) {
				if _, err = s.grantTx(ctx, tx, local, newPlan, "upgrade", key, inv.ID, diff, s.now(), windowEnd); err != nil {
					return id, err
				}
			}
		}
	}
	return id, tx.Commit(ctx)
}

// currentWindowEnd is the end of the period grant window that covers now.
func (s *SubscriptionService) currentWindowEnd(ctx context.Context, tx pgx.Tx, subscriptionID int64) (time.Time, error) {
	var end time.Time
	err := tx.QueryRow(ctx, `
		SELECT window_end FROM subscription_grants
		WHERE subscription_id=$1 AND kind='period' AND window_start <= $2 AND window_end > $2
		ORDER BY window_end DESC LIMIT 1`, subscriptionID, s.now()).Scan(&end)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, nil
	}
	return end, err
}

// grantDueMonthlyWindows grants the monthly windows of a yearly subscription that have
// started but not been granted. Each window has a fixed grant key, so it is granted once.
func (s *SubscriptionService) grantDueMonthlyWindows(ctx context.Context, subscriptionID int64) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	local, err := s.lockSubscription(ctx, tx, subscriptionID)
	if err != nil {
		return err
	}
	if local.Status != SubActive && local.Status != SubCanceled {
		return nil
	}
	if local.CurrentPeriodStart == nil || local.CurrentPeriodEnd == nil {
		return nil
	}
	plan, err := s.planByID(ctx, tx, local.planID)
	if err != nil || plan.Interval != "year" {
		return err
	}
	// The first window of the current period was granted from its paid invoice.
	var invoiceID string
	err = tx.QueryRow(ctx, `
		SELECT invoice_id FROM subscription_grants
		WHERE subscription_id=$1 AND kind='period' AND grant_key LIKE '%:m1' AND window_start=$2
		ORDER BY id DESC LIMIT 1`, subscriptionID, *local.CurrentPeriodStart).Scan(&invoiceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	now := s.now()
	for k := 2; k <= 12; k++ {
		from, to := monthlyWindow(*local.CurrentPeriodStart, *local.CurrentPeriodEnd, k)
		if from.After(now) || !from.Before(*local.CurrentPeriodEnd) {
			break
		}
		if _, err := s.grantTx(ctx, tx, local, plan, "period", fmt.Sprintf("%s:m%d", invoiceID, k), invoiceID, plan.MonthlyCredits, from, to); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// ReconcileSubscriptions grants due yearly windows, repairs grants missed because a
// webhook never arrived, and expires abandoned checkouts. It is safe to run repeatedly.
func (s *SubscriptionService) ReconcileSubscriptions(ctx context.Context) (int, error) {
	if err := s.expireStaleCheckouts(ctx, 0); err != nil {
		return 0, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT s.id, COALESCE(s.stripe_subscription_id,''),
		       NOT EXISTS (
		         SELECT 1 FROM subscription_grants g
		         WHERE g.subscription_id=s.id AND g.kind='period' AND g.window_start <= $1 AND g.window_end > $1)
		FROM subscriptions s
		WHERE s.status IN ('active','canceled','suspended') AND s.stripe_subscription_id IS NOT NULL`, s.now())
	if err != nil {
		return 0, err
	}
	type item struct {
		id       int64
		stripeID string
		missing  bool
	}
	var items []item
	for rows.Next() {
		var it item
		if err := rows.Scan(&it.id, &it.stripeID, &it.missing); err != nil {
			rows.Close()
			return 0, err
		}
		items = append(items, it)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	processed := 0
	for _, it := range items {
		var err error
		if it.missing {
			// No grant covers now: check Stripe for a paid invoice we never heard about.
			_, err = s.SyncStripeSubscription(ctx, it.stripeID)
		} else {
			err = s.grantDueMonthlyWindows(ctx, it.id)
		}
		if err != nil {
			log.Printf("subscription %d reconciliation failed: %v", it.id, err)
			continue
		}
		processed++
	}
	return processed, nil
}

// AdminResync refreshes one subscription from Stripe and grants anything missing.
func (s *SubscriptionService) AdminResync(ctx context.Context, publicID string) (*SubscriptionDTO, error) {
	var stripeID string
	if err := s.db.QueryRow(ctx, `SELECT COALESCE(stripe_subscription_id,'') FROM subscriptions WHERE public_id=$1`, publicID).Scan(&stripeID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNoSubscription
		}
		return nil, err
	}
	if stripeID == "" {
		return nil, errors.New("该订阅尚未完成结账，无法同步")
	}
	if _, err := s.SyncStripeSubscription(ctx, stripeID); err != nil {
		return nil, err
	}
	d, _, err := s.AdminSubscription(ctx, publicID)
	return d, err
}

// ---------------------------------------------------------------------------
// Changing a subscription
// ---------------------------------------------------------------------------

// ChangePlan upgrades immediately (same interval, higher tier) or schedules any other
// change for the next period. Choosing the current plan again cancels a scheduled change.
func (s *SubscriptionService) ChangePlan(ctx context.Context, userID int64, planCode string) (*SubscriptionDTO, error) {
	local, err := s.openSubscription(ctx, s.db, userID, false)
	if err != nil {
		return nil, err
	}
	if local.Status != SubActive || local.stripeSubID == "" {
		return nil, ErrSubscriptionNotReady
	}
	target, err := s.planByCode(ctx, planCode)
	if err != nil {
		return nil, err
	}
	current, err := s.planByID(ctx, s.db, local.planID)
	if err != nil {
		return nil, err
	}
	if target.ID == current.ID {
		return s.RevertPendingChange(ctx, userID)
	}
	if !target.IsEnabled {
		return nil, ErrPlanUnavailable
	}
	price, ok := target.price(local.Currency)
	if !ok {
		return nil, fmt.Errorf("该套餐暂不支持 %s 支付", local.Currency)
	}
	stripeSub, err := s.stripe.GetSubscription(ctx, local.stripeSubID)
	if err != nil {
		return nil, err
	}
	if target.Interval == current.Interval && target.TierRank > current.TierRank {
		if stripeSub.ScheduleID != "" {
			if err := s.stripe.ReleaseSchedule(ctx, stripeSub.ScheduleID); err != nil {
				return nil, err
			}
		}
		updated, err := s.stripe.UpdateSubscriptionPrice(ctx, stripeSub.ID, stripeSub.ItemID, price.StripePriceID, "always_invoice", "pending_if_incomplete")
		if err != nil {
			return nil, err
		}
		if updated.HasPendingUpdate || updated.PriceID != price.StripePriceID {
			return nil, ErrUpgradePaymentFailed
		}
		if _, err := s.db.Exec(ctx, `UPDATE subscriptions SET pending_plan_id=NULL, stripe_schedule_id=NULL, updated_at=now() WHERE id=$1`, local.ID); err != nil {
			return nil, err
		}
		// The proration invoice was paid synchronously; grant now instead of waiting
		// for the webhook. Both paths share the grant key.
		if updated.LatestInvoiceID != "" {
			if _, err := s.processInvoice(ctx, updated.LatestInvoiceID); err != nil {
				return nil, err
			}
		}
		return s.MySubscription(ctx, userID)
	}
	scheduleID, err := s.stripe.ScheduleNextPeriodPrice(ctx, stripeSub, price.StripePriceID)
	if err != nil {
		return nil, err
	}
	if _, err := s.db.Exec(ctx, `UPDATE subscriptions SET pending_plan_id=$1, stripe_schedule_id=$2, updated_at=now() WHERE id=$3`, target.ID, scheduleID, local.ID); err != nil {
		return nil, err
	}
	return s.MySubscription(ctx, userID)
}

// RevertPendingChange cancels a scheduled downgrade or interval change.
func (s *SubscriptionService) RevertPendingChange(ctx context.Context, userID int64) (*SubscriptionDTO, error) {
	local, err := s.openSubscription(ctx, s.db, userID, false)
	if err != nil {
		return nil, err
	}
	if local.stripeSchedule != "" {
		if err := s.stripe.ReleaseSchedule(ctx, local.stripeSchedule); err != nil {
			return nil, err
		}
	}
	if _, err := s.db.Exec(ctx, `UPDATE subscriptions SET pending_plan_id=NULL, stripe_schedule_id=NULL, updated_at=now() WHERE id=$1`, local.ID); err != nil {
		return nil, err
	}
	return s.MySubscription(ctx, userID)
}

// Cancel stops renewal; the current period's benefits and credits stay until it ends.
func (s *SubscriptionService) Cancel(ctx context.Context, userID int64) (*SubscriptionDTO, error) {
	local, err := s.openSubscription(ctx, s.db, userID, false)
	if err != nil {
		return nil, err
	}
	if (local.Status != SubActive && local.Status != SubSuspended) || local.stripeSubID == "" {
		return nil, ErrSubscriptionNotReady
	}
	if local.stripeSchedule != "" {
		if err := s.stripe.ReleaseSchedule(ctx, local.stripeSchedule); err != nil {
			return nil, err
		}
	}
	updated, err := s.stripe.SetCancelAtPeriodEnd(ctx, local.stripeSubID, true)
	if err != nil {
		return nil, err
	}
	if err := s.applyLocalCancel(ctx, local, updated); err != nil {
		return nil, err
	}
	return s.MySubscription(ctx, userID)
}

// Resume undoes a cancellation before the period ends.
func (s *SubscriptionService) Resume(ctx context.Context, userID int64) (*SubscriptionDTO, error) {
	local, err := s.openSubscription(ctx, s.db, userID, false)
	if err != nil {
		return nil, err
	}
	if local.Status != SubCanceled || local.stripeSubID == "" {
		return nil, ErrSubscriptionNotReady
	}
	updated, err := s.stripe.SetCancelAtPeriodEnd(ctx, local.stripeSubID, false)
	if err != nil {
		return nil, err
	}
	if err := s.applyLocalCancel(ctx, local, updated); err != nil {
		return nil, err
	}
	return s.MySubscription(ctx, userID)
}

func (s *SubscriptionService) applyLocalCancel(ctx context.Context, local SubscriptionDTO, updated StripeSubscription) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	fresh, err := s.lockSubscription(ctx, tx, local.ID)
	if err != nil {
		return err
	}
	if _, err := s.applyStripeState(ctx, tx, fresh, updated); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// PortalURL returns a Stripe Customer Portal link for payment methods and invoices.
func (s *SubscriptionService) PortalURL(ctx context.Context, userID int64, fallbackBase string) (string, error) {
	base, err := s.returnBase(fallbackBase)
	if err != nil {
		return "", err
	}
	var customerID string
	if err := s.db.QueryRow(ctx, `SELECT COALESCE(stripe_customer_id,'') FROM users WHERE id=$1`, userID).Scan(&customerID); err != nil {
		return "", err
	}
	if customerID == "" {
		return "", ErrNoSubscription
	}
	return s.stripe.CreatePortalSession(ctx, customerID, base+"/app/subscription")
}

// ---------------------------------------------------------------------------
// Webhooks
// ---------------------------------------------------------------------------

type stripeEventEnvelope struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	Data struct {
		Object struct {
			ID                string          `json:"id"`
			Mode              string          `json:"mode"`
			ClientReferenceID string          `json:"client_reference_id"`
			Subscription      json.RawMessage `json:"subscription"`
			Charge            json.RawMessage `json:"charge"`
			Reason            string          `json:"reason"`
		} `json:"object"`
	} `json:"data"`
}

// VerifyWebhook checks the Stripe signature with the configured webhook secret.
func (s *SubscriptionService) VerifyWebhook(ctx context.Context, raw []byte, signature string) error {
	cfg, err := s.payment.ProviderConfig(ctx)
	if err != nil {
		return err
	}
	if !cfg.StripeWebhookReady() {
		return errors.New("Stripe webhook 配置不完整")
	}
	return VerifyStripeSignature(cfg.StripeWebhookSecret, raw, signature, s.now())
}

// IsSubscriptionEvent reports whether a verified Stripe event belongs to subscriptions
// rather than one-time payments.
func IsSubscriptionEvent(raw []byte) bool {
	var ev stripeEventEnvelope
	if json.Unmarshal(raw, &ev) != nil {
		return false
	}
	switch {
	case strings.HasPrefix(ev.Type, "checkout.session."):
		return ev.Data.Object.Mode == "subscription"
	case ev.Type == "invoice.paid", ev.Type == "invoice.payment_failed",
		ev.Type == "customer.subscription.updated", ev.Type == "customer.subscription.deleted",
		ev.Type == "charge.dispute.created":
		return true
	}
	return false
}

// HandleStripeEvent processes a verified subscription event once. Repeated deliveries of
// a processed event are acknowledged without side effects; failed ones are retried.
func (s *SubscriptionService) HandleStripeEvent(ctx context.Context, raw []byte) error {
	var ev stripeEventEnvelope
	if err := json.Unmarshal(raw, &ev); err != nil || ev.ID == "" {
		return errors.New("Stripe webhook 数据格式错误")
	}
	var result string
	err := s.db.QueryRow(ctx, `
		INSERT INTO stripe_events (event_id, type, object_id) VALUES ($1,$2,$3)
		ON CONFLICT (event_id) DO UPDATE SET event_id=EXCLUDED.event_id
		RETURNING result`, ev.ID, ev.Type, ev.Data.Object.ID).Scan(&result)
	if err != nil {
		return err
	}
	if result == "processed" || result == "ignored" {
		return nil
	}
	subID, outcome, handleErr := s.dispatch(ctx, ev)
	status, message := outcome, ""
	if handleErr != nil {
		status, message = "failed", handleErr.Error()
	}
	if _, err := s.db.Exec(ctx, `
		UPDATE stripe_events SET result=$1, error=$2, processed_at=now(), subscription_id=COALESCE(NULLIF($3::bigint,0), subscription_id)
		WHERE event_id=$4`, status, message, subID, ev.ID); err != nil {
		return err
	}
	return handleErr
}

func (s *SubscriptionService) dispatch(ctx context.Context, ev stripeEventEnvelope) (int64, string, error) {
	obj := ev.Data.Object
	switch ev.Type {
	case "checkout.session.completed", "checkout.session.async_payment_succeeded":
		session, err := s.stripe.GetCheckoutSession(ctx, obj.ID)
		if err != nil {
			return 0, "", err
		}
		if session.SubscriptionID == "" {
			return 0, "ignored", nil
		}
		var id int64
		err = s.db.QueryRow(ctx, `
			UPDATE subscriptions SET stripe_subscription_id=$1, updated_at=now()
			WHERE public_id=$2 AND (stripe_subscription_id IS NULL OR stripe_subscription_id=$1) RETURNING id`,
			session.SubscriptionID, session.ClientReferenceID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, "ignored", nil
		}
		if err != nil {
			return 0, "", err
		}
		_, err = s.SyncStripeSubscription(ctx, session.SubscriptionID)
		return id, "processed", err
	case "checkout.session.expired":
		var id int64
		err := s.db.QueryRow(ctx, `
			UPDATE subscriptions SET status='expired', ended_at=now(), updated_at=now()
			WHERE checkout_session_id=$1 AND status='incomplete' RETURNING id`, obj.ID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, "ignored", nil
		}
		return id, "processed", err
	case "invoice.paid":
		id, err := s.processInvoice(ctx, obj.ID)
		if err == nil && id != 0 {
			err = s.grantDueMonthlyWindows(ctx, id)
		}
		if id == 0 && err == nil {
			return 0, "ignored", nil
		}
		return id, "processed", err
	case "invoice.payment_failed":
		inv, err := s.stripe.GetInvoice(ctx, obj.ID)
		if err != nil {
			return 0, "", err
		}
		if inv.BillingReason != "subscription_cycle" || inv.SubscriptionID == "" {
			return 0, "ignored", nil
		}
		var id int64
		err = s.db.QueryRow(ctx, `
			UPDATE subscriptions SET status='suspended', updated_at=now()
			WHERE stripe_subscription_id=$1 AND status IN ('active','canceled','suspended') RETURNING id`, inv.SubscriptionID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, "ignored", nil
		}
		return id, "processed", err
	case "customer.subscription.updated", "customer.subscription.deleted":
		id, err := s.SyncStripeSubscription(ctx, obj.ID)
		if id == 0 && err == nil {
			return 0, "ignored", nil
		}
		return id, "processed", err
	case "charge.dispute.created":
		chargeID := expandableID(obj.Charge)
		if chargeID == "" {
			return 0, "ignored", nil
		}
		charge, err := s.stripe.GetCharge(ctx, chargeID)
		if err != nil {
			return 0, "", err
		}
		if charge.InvoiceID == "" {
			return 0, "ignored", nil
		}
		inv, err := s.stripe.GetInvoice(ctx, charge.InvoiceID)
		if err != nil {
			return 0, "", err
		}
		var id int64
		err = s.db.QueryRow(ctx, `
			UPDATE subscriptions SET dispute_flag=true, dispute_note=$1, updated_at=now()
			WHERE stripe_subscription_id=$2 RETURNING id`,
			fmt.Sprintf("拒付 %s（原因：%s，账单 %s）", obj.ID, obj.Reason, inv.ID), inv.SubscriptionID).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, "ignored", nil
		}
		return id, "processed", err
	}
	return 0, "ignored", nil
}
