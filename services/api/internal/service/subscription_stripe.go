package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// stripeAPIVersion pins the shape of every object the subscription code reads back from
// Stripe, independent of the account's default API version. Webhook payloads are only
// used for the event id, type and object id; objects are always fetched again.
const stripeAPIVersion = "2024-06-20"

// StripeBilling is the subset of the Stripe API used by subscriptions. The production
// implementation calls Stripe over HTTP; tests point it at a local fake.
type StripeBilling interface {
	CreateCustomer(ctx context.Context, email, userPublicID string) (string, error)
	CreateSubscriptionCheckout(ctx context.Context, in StripeCheckoutInput) (checkoutURL, sessionID string, err error)
	GetCheckoutSession(ctx context.Context, id string) (StripeCheckoutSession, error)
	GetSubscription(ctx context.Context, id string) (StripeSubscription, error)
	UpdateSubscriptionPrice(ctx context.Context, subscriptionID, itemID, priceID, prorationBehavior, paymentBehavior string) (StripeSubscription, error)
	SetCancelAtPeriodEnd(ctx context.Context, subscriptionID string, cancel bool) (StripeSubscription, error)
	ScheduleNextPeriodPrice(ctx context.Context, sub StripeSubscription, nextPriceID string) (scheduleID string, err error)
	ReleaseSchedule(ctx context.Context, scheduleID string) error
	GetInvoice(ctx context.Context, id string) (StripeInvoice, error)
	GetCharge(ctx context.Context, id string) (StripeCharge, error)
	GetPrice(ctx context.Context, id string) (StripePrice, error)
	CreatePortalSession(ctx context.Context, customerID, returnURL string) (string, error)
}

type StripeCheckoutInput struct {
	CustomerID     string
	PriceID        string
	ClientRef      string
	SuccessURL     string
	CancelURL      string
	ExpiresAt      time.Time
	IdempotencyKey string
	Metadata       map[string]string
}

type StripeCheckoutSession struct {
	ID                string
	Mode              string
	Status            string
	ClientReferenceID string
	SubscriptionID    string
}

type StripeSubscription struct {
	ID                 string
	Status             string
	CustomerID         string
	ItemID             string
	PriceID            string
	CurrentPeriodStart time.Time
	CurrentPeriodEnd   time.Time
	CancelAtPeriodEnd  bool
	LatestInvoiceID    string
	ScheduleID         string
	HasPendingUpdate   bool
	Metadata           map[string]string
}

type StripeInvoice struct {
	ID             string
	SubscriptionID string
	Status         string
	BillingReason  string
	Paid           bool
	// PriceIDs lists the recurring prices on the invoice, newest line last.
	PriceIDs    []string
	PeriodStart time.Time
	PeriodEnd   time.Time
}

type StripeCharge struct {
	ID        string
	InvoiceID string
}

type StripePrice struct {
	ID          string
	Active      bool
	Currency    string
	UnitAmount  int64
	Type        string
	Interval    string
	TaxBehavior string
}

type stripeHTTP struct {
	payment *PaymentService
}

func (c stripeHTTP) request(ctx context.Context, method, path string, form url.Values, idempotencyKey string) ([]byte, error) {
	cfg, err := c.payment.ProviderConfig(ctx)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(cfg.StripeSecretKey) == "" {
		return nil, errors.New("Stripe 密钥未配置")
	}
	headers := map[string]string{
		"Authorization":  "Bearer " + cfg.StripeSecretKey,
		"Stripe-Version": stripeAPIVersion,
	}
	var body []byte
	if form != nil {
		headers["Content-Type"] = "application/x-www-form-urlencoded"
		body = []byte(form.Encode())
	}
	if idempotencyKey != "" {
		headers["Idempotency-Key"] = idempotencyKey
	}
	raw, status, err := c.payment.providerRequest(ctx, method, strings.TrimRight(c.payment.stripeAPIBase, "/")+path, headers, body)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, paymentProviderAPIError("Stripe", status, raw)
	}
	return raw, nil
}

type stripeSubscriptionJSON struct {
	ID                 string            `json:"id"`
	Status             string            `json:"status"`
	Customer           string            `json:"customer"`
	CurrentPeriodStart int64             `json:"current_period_start"`
	CurrentPeriodEnd   int64             `json:"current_period_end"`
	CancelAtPeriodEnd  bool              `json:"cancel_at_period_end"`
	LatestInvoice      json.RawMessage   `json:"latest_invoice"`
	Schedule           json.RawMessage   `json:"schedule"`
	PendingUpdate      json.RawMessage   `json:"pending_update"`
	Metadata           map[string]string `json:"metadata"`
	Items              struct {
		Data []struct {
			ID                 string `json:"id"`
			CurrentPeriodStart int64  `json:"current_period_start"`
			CurrentPeriodEnd   int64  `json:"current_period_end"`
			Price              struct {
				ID string `json:"id"`
			} `json:"price"`
		} `json:"data"`
	} `json:"items"`
}

// expandableID reads a Stripe field that is either an id string or an expanded object.
func expandableID(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var id string
	if json.Unmarshal(raw, &id) == nil {
		return id
	}
	var obj struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(raw, &obj)
	return obj.ID
}

func parseStripeSubscription(raw []byte) (StripeSubscription, error) {
	var v stripeSubscriptionJSON
	if err := json.Unmarshal(raw, &v); err != nil || v.ID == "" {
		return StripeSubscription{}, errors.New("Stripe 返回的订阅无效")
	}
	sub := StripeSubscription{
		ID: v.ID, Status: v.Status, CustomerID: v.Customer, CancelAtPeriodEnd: v.CancelAtPeriodEnd,
		LatestInvoiceID: expandableID(v.LatestInvoice), ScheduleID: expandableID(v.Schedule),
		HasPendingUpdate: len(v.PendingUpdate) > 0 && string(v.PendingUpdate) != "null",
		Metadata:         v.Metadata,
	}
	start, end := v.CurrentPeriodStart, v.CurrentPeriodEnd
	if len(v.Items.Data) > 0 {
		item := v.Items.Data[0]
		sub.ItemID = item.ID
		sub.PriceID = item.Price.ID
		// Newer API versions report the period on the item.
		if start == 0 {
			start, end = item.CurrentPeriodStart, item.CurrentPeriodEnd
		}
	}
	if start > 0 {
		sub.CurrentPeriodStart = time.Unix(start, 0).UTC()
	}
	if end > 0 {
		sub.CurrentPeriodEnd = time.Unix(end, 0).UTC()
	}
	return sub, nil
}

func (c stripeHTTP) CreateCustomer(ctx context.Context, email, userPublicID string) (string, error) {
	form := url.Values{}
	if email != "" {
		form.Set("email", email)
	}
	form.Set("metadata[user_public_id]", userPublicID)
	raw, err := c.request(ctx, http.MethodPost, "/v1/customers", form, "customer-"+userPublicID)
	if err != nil {
		return "", err
	}
	var v struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(raw, &v) != nil || v.ID == "" {
		return "", errors.New("Stripe 返回的客户无效")
	}
	return v.ID, nil
}

func (c stripeHTTP) CreateSubscriptionCheckout(ctx context.Context, in StripeCheckoutInput) (string, string, error) {
	form := url.Values{}
	form.Set("mode", "subscription")
	form.Set("customer", in.CustomerID)
	form.Set("client_reference_id", in.ClientRef)
	form.Set("success_url", in.SuccessURL)
	form.Set("cancel_url", in.CancelURL)
	form.Set("expires_at", strconv.FormatInt(in.ExpiresAt.Unix(), 10))
	form.Set("line_items[0][price]", in.PriceID)
	form.Set("line_items[0][quantity]", "1")
	for k, v := range in.Metadata {
		form.Set("metadata["+k+"]", v)
		form.Set("subscription_data[metadata]["+k+"]", v)
	}
	raw, err := c.request(ctx, http.MethodPost, "/v1/checkout/sessions", form, in.IdempotencyKey)
	if err != nil {
		return "", "", err
	}
	var v struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	}
	if json.Unmarshal(raw, &v) != nil || v.ID == "" || !validHTTPURL(v.URL) {
		return "", "", errors.New("Stripe 返回的 Checkout Session 无效")
	}
	return v.URL, v.ID, nil
}

func (c stripeHTTP) GetCheckoutSession(ctx context.Context, id string) (StripeCheckoutSession, error) {
	raw, err := c.request(ctx, http.MethodGet, "/v1/checkout/sessions/"+url.PathEscape(id), nil, "")
	if err != nil {
		return StripeCheckoutSession{}, err
	}
	var v struct {
		ID                string          `json:"id"`
		Mode              string          `json:"mode"`
		Status            string          `json:"status"`
		ClientReferenceID string          `json:"client_reference_id"`
		Subscription      json.RawMessage `json:"subscription"`
	}
	if json.Unmarshal(raw, &v) != nil || v.ID == "" {
		return StripeCheckoutSession{}, errors.New("Stripe 返回的 Checkout Session 无效")
	}
	return StripeCheckoutSession{ID: v.ID, Mode: v.Mode, Status: v.Status, ClientReferenceID: v.ClientReferenceID, SubscriptionID: expandableID(v.Subscription)}, nil
}

func (c stripeHTTP) GetSubscription(ctx context.Context, id string) (StripeSubscription, error) {
	raw, err := c.request(ctx, http.MethodGet, "/v1/subscriptions/"+url.PathEscape(id), nil, "")
	if err != nil {
		return StripeSubscription{}, err
	}
	return parseStripeSubscription(raw)
}

func (c stripeHTTP) UpdateSubscriptionPrice(ctx context.Context, subscriptionID, itemID, priceID, prorationBehavior, paymentBehavior string) (StripeSubscription, error) {
	form := url.Values{}
	form.Set("items[0][id]", itemID)
	form.Set("items[0][price]", priceID)
	form.Set("proration_behavior", prorationBehavior)
	if paymentBehavior != "" {
		form.Set("payment_behavior", paymentBehavior)
	}
	raw, err := c.request(ctx, http.MethodPost, "/v1/subscriptions/"+url.PathEscape(subscriptionID), form, "")
	if err != nil {
		return StripeSubscription{}, err
	}
	return parseStripeSubscription(raw)
}

func (c stripeHTTP) SetCancelAtPeriodEnd(ctx context.Context, subscriptionID string, cancel bool) (StripeSubscription, error) {
	form := url.Values{}
	form.Set("cancel_at_period_end", strconv.FormatBool(cancel))
	raw, err := c.request(ctx, http.MethodPost, "/v1/subscriptions/"+url.PathEscape(subscriptionID), form, "")
	if err != nil {
		return StripeSubscription{}, err
	}
	return parseStripeSubscription(raw)
}

// ScheduleNextPeriodPrice keeps the current price until the period ends and switches to
// nextPriceID from the next period, using a subscription schedule. Changing the price
// directly would bill immediately when the interval changes.
func (c stripeHTTP) ScheduleNextPeriodPrice(ctx context.Context, sub StripeSubscription, nextPriceID string) (string, error) {
	scheduleID := sub.ScheduleID
	if scheduleID == "" {
		form := url.Values{}
		form.Set("from_subscription", sub.ID)
		raw, err := c.request(ctx, http.MethodPost, "/v1/subscription_schedules", form, "")
		if err != nil {
			return "", err
		}
		var v struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(raw, &v) != nil || v.ID == "" {
			return "", errors.New("Stripe 返回的订阅计划无效")
		}
		scheduleID = v.ID
	}
	form := url.Values{}
	form.Set("end_behavior", "release")
	form.Set("phases[0][items][0][price]", sub.PriceID)
	form.Set("phases[0][items][0][quantity]", "1")
	form.Set("phases[0][start_date]", strconv.FormatInt(sub.CurrentPeriodStart.Unix(), 10))
	form.Set("phases[0][end_date]", strconv.FormatInt(sub.CurrentPeriodEnd.Unix(), 10))
	form.Set("phases[0][proration_behavior]", "none")
	form.Set("phases[1][items][0][price]", nextPriceID)
	form.Set("phases[1][items][0][quantity]", "1")
	form.Set("phases[1][iterations]", "1")
	form.Set("phases[1][proration_behavior]", "none")
	if _, err := c.request(ctx, http.MethodPost, "/v1/subscription_schedules/"+url.PathEscape(scheduleID), form, ""); err != nil {
		return "", err
	}
	return scheduleID, nil
}

func (c stripeHTTP) ReleaseSchedule(ctx context.Context, scheduleID string) error {
	_, err := c.request(ctx, http.MethodPost, "/v1/subscription_schedules/"+url.PathEscape(scheduleID)+"/release", url.Values{}, "")
	return err
}

func (c stripeHTTP) GetInvoice(ctx context.Context, id string) (StripeInvoice, error) {
	raw, err := c.request(ctx, http.MethodGet, "/v1/invoices/"+url.PathEscape(id), nil, "")
	if err != nil {
		return StripeInvoice{}, err
	}
	return parseStripeInvoice(raw)
}

func parseStripeInvoice(raw []byte) (StripeInvoice, error) {
	var v struct {
		ID            string          `json:"id"`
		Status        string          `json:"status"`
		Paid          bool            `json:"paid"`
		BillingReason string          `json:"billing_reason"`
		Subscription  json.RawMessage `json:"subscription"`
		Parent        struct {
			SubscriptionDetails struct {
				Subscription json.RawMessage `json:"subscription"`
			} `json:"subscription_details"`
		} `json:"parent"`
		Lines struct {
			Data []struct {
				Proration bool `json:"proration"`
				Period    struct {
					Start int64 `json:"start"`
					End   int64 `json:"end"`
				} `json:"period"`
				Price *struct {
					ID string `json:"id"`
				} `json:"price"`
			} `json:"data"`
		} `json:"lines"`
	}
	if json.Unmarshal(raw, &v) != nil || v.ID == "" {
		return StripeInvoice{}, errors.New("Stripe 返回的账单无效")
	}
	inv := StripeInvoice{ID: v.ID, Status: v.Status, BillingReason: v.BillingReason, Paid: v.Paid || v.Status == "paid"}
	inv.SubscriptionID = expandableID(v.Subscription)
	if inv.SubscriptionID == "" {
		inv.SubscriptionID = expandableID(v.Parent.SubscriptionDetails.Subscription)
	}
	for _, line := range v.Lines.Data {
		if line.Price != nil && line.Price.ID != "" && !line.Proration {
			inv.PriceIDs = append(inv.PriceIDs, line.Price.ID)
			if line.Period.Start > 0 {
				inv.PeriodStart = time.Unix(line.Period.Start, 0).UTC()
				inv.PeriodEnd = time.Unix(line.Period.End, 0).UTC()
			}
		}
	}
	return inv, nil
}

func (c stripeHTTP) GetCharge(ctx context.Context, id string) (StripeCharge, error) {
	raw, err := c.request(ctx, http.MethodGet, "/v1/charges/"+url.PathEscape(id), nil, "")
	if err != nil {
		return StripeCharge{}, err
	}
	var v struct {
		ID      string          `json:"id"`
		Invoice json.RawMessage `json:"invoice"`
	}
	if json.Unmarshal(raw, &v) != nil || v.ID == "" {
		return StripeCharge{}, errors.New("Stripe 返回的扣款无效")
	}
	return StripeCharge{ID: v.ID, InvoiceID: expandableID(v.Invoice)}, nil
}

func (c stripeHTTP) GetPrice(ctx context.Context, id string) (StripePrice, error) {
	raw, err := c.request(ctx, http.MethodGet, "/v1/prices/"+url.PathEscape(id), nil, "")
	if err != nil {
		return StripePrice{}, err
	}
	var v struct {
		ID          string `json:"id"`
		Active      bool   `json:"active"`
		Currency    string `json:"currency"`
		UnitAmount  int64  `json:"unit_amount"`
		Type        string `json:"type"`
		TaxBehavior string `json:"tax_behavior"`
		Recurring   *struct {
			Interval      string `json:"interval"`
			IntervalCount int    `json:"interval_count"`
		} `json:"recurring"`
	}
	if json.Unmarshal(raw, &v) != nil || v.ID == "" {
		return StripePrice{}, fmt.Errorf("Stripe 价格 %s 无效", id)
	}
	p := StripePrice{ID: v.ID, Active: v.Active, Currency: strings.ToUpper(v.Currency), UnitAmount: v.UnitAmount, Type: v.Type, TaxBehavior: v.TaxBehavior}
	if v.Recurring != nil && (v.Recurring.IntervalCount == 0 || v.Recurring.IntervalCount == 1) {
		p.Interval = v.Recurring.Interval
	}
	return p, nil
}

func (c stripeHTTP) CreatePortalSession(ctx context.Context, customerID, returnURL string) (string, error) {
	form := url.Values{}
	form.Set("customer", customerID)
	form.Set("return_url", returnURL)
	raw, err := c.request(ctx, http.MethodPost, "/v1/billing_portal/sessions", form, "")
	if err != nil {
		return "", err
	}
	var v struct {
		URL string `json:"url"`
	}
	if json.Unmarshal(raw, &v) != nil || !validHTTPURL(v.URL) {
		return "", errors.New("Stripe 返回的管理页面无效")
	}
	return v.URL, nil
}
