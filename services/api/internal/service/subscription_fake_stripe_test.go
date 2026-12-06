package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// fakeStripe is an in-memory stand-in for Stripe Billing. Tests drive it explicitly
// (complete a checkout, renew, fail a renewal) and then deliver the matching events.
type fakeStripe struct {
	mu          sync.Mutex
	seq         int
	now         func() time.Time
	prices      map[string]StripePrice
	sessions    map[string]*fakeSession
	subs        map[string]*fakeSub
	invoices    map[string]StripeInvoice
	charges     map[string]StripeCharge
	schedules   map[string]string // schedule id -> next price id
	failUpgrade bool
	// failNextInvoiceRead makes the next GetInvoice call fail, as a Stripe outage would.
	failNextInvoiceRead bool
	calls               []string
}

type fakeSession struct {
	StripeCheckoutSession
	priceID  string
	customer string
	metadata map[string]string
}

type fakeSub struct {
	StripeSubscription
	interval string
}

func newFakeStripe(now func() time.Time) *fakeStripe {
	return &fakeStripe{
		now: now, prices: map[string]StripePrice{}, sessions: map[string]*fakeSession{}, subs: map[string]*fakeSub{},
		invoices: map[string]StripeInvoice{}, charges: map[string]StripeCharge{}, schedules: map[string]string{},
	}
}

func (f *fakeStripe) id(prefix string) string {
	f.seq++
	return fmt.Sprintf("%s_fake%d_%d", prefix, time.Now().UnixNano(), f.seq)
}

func (f *fakeStripe) addPrice(currency, interval string, unitAmount int64, recurring bool) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := f.id("price")
	p := StripePrice{ID: id, Active: true, Currency: currency, UnitAmount: unitAmount, Type: "one_time"}
	if recurring {
		p.Type, p.Interval = "recurring", interval
	}
	f.prices[id] = p
	return id
}

func (f *fakeStripe) periodEnd(start time.Time, interval string) time.Time {
	if interval == "year" {
		return addMonthsClamped(start, 12)
	}
	return addMonthsClamped(start, 1)
}

func (f *fakeStripe) CreateCustomer(ctx context.Context, email, userPublicID string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.id("cus"), nil
}

func (f *fakeStripe) CreateSubscriptionCheckout(ctx context.Context, in StripeCheckoutInput) (string, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := f.id("cs")
	f.sessions[id] = &fakeSession{
		StripeCheckoutSession: StripeCheckoutSession{ID: id, Mode: "subscription", Status: "open", ClientReferenceID: in.ClientRef},
		priceID:               in.PriceID, customer: in.CustomerID, metadata: in.Metadata,
	}
	return "https://checkout.stripe.test/" + id, id, nil
}

// completeCheckout creates the subscription and its first invoice. With paid=false the
// invoice stays open (payment not confirmed yet).
func (f *fakeStripe) completeCheckout(sessionID string, paid bool) (subID, invoiceID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	session := f.sessions[sessionID]
	price := f.prices[session.priceID]
	start := f.now().UTC().Truncate(time.Second)
	sub := &fakeSub{interval: price.Interval, StripeSubscription: StripeSubscription{
		ID: f.id("sub"), Status: "active", CustomerID: session.customer, ItemID: f.id("si"), PriceID: price.ID,
		CurrentPeriodStart: start, CurrentPeriodEnd: f.periodEnd(start, price.Interval), Metadata: session.metadata,
	}}
	if !paid {
		sub.Status = "incomplete"
	}
	inv := StripeInvoice{ID: f.id("in"), SubscriptionID: sub.ID, BillingReason: "subscription_create", Paid: paid,
		PriceIDs: []string{price.ID}, PeriodStart: sub.CurrentPeriodStart, PeriodEnd: sub.CurrentPeriodEnd, Status: "open"}
	if paid {
		inv.Status = "paid"
	}
	f.invoices[inv.ID] = inv
	sub.LatestInvoiceID = inv.ID
	f.subs[sub.ID] = sub
	session.Status, session.SubscriptionID = "complete", sub.ID
	return sub.ID, inv.ID
}

// payInvoice marks an open invoice paid (for example after a successful retry).
func (f *fakeStripe) payInvoice(invoiceID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	inv := f.invoices[invoiceID]
	inv.Paid, inv.Status = true, "paid"
	f.invoices[invoiceID] = inv
	if sub := f.subs[inv.SubscriptionID]; sub != nil {
		sub.Status = "active"
	}
}

// renew starts the next period (applying a scheduled price) and creates its invoice.
func (f *fakeStripe) renew(subID string, paid bool) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	sub := f.subs[subID]
	if sub.ScheduleID != "" {
		sub.PriceID = f.schedules[sub.ScheduleID]
		sub.interval = f.prices[sub.PriceID].Interval
		delete(f.schedules, sub.ScheduleID)
		sub.ScheduleID = ""
	}
	start := sub.CurrentPeriodEnd
	sub.CurrentPeriodStart, sub.CurrentPeriodEnd = start, f.periodEnd(start, sub.interval)
	inv := StripeInvoice{ID: f.id("in"), SubscriptionID: sub.ID, BillingReason: "subscription_cycle", Paid: paid,
		PriceIDs: []string{sub.PriceID}, PeriodStart: sub.CurrentPeriodStart, PeriodEnd: sub.CurrentPeriodEnd, Status: "open"}
	if paid {
		inv.Status = "paid"
		sub.Status = "active"
	} else {
		sub.Status = "past_due"
	}
	f.invoices[inv.ID] = inv
	sub.LatestInvoiceID = inv.ID
	return inv.ID
}

func (f *fakeStripe) endSubscription(subID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.subs[subID].Status = "canceled"
}

func (f *fakeStripe) addDispute(invoiceID string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := f.id("ch")
	f.charges[id] = StripeCharge{ID: id, InvoiceID: invoiceID}
	return id
}

func (f *fakeStripe) GetCheckoutSession(ctx context.Context, id string) (StripeCheckoutSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.sessions[id]
	if !ok {
		return StripeCheckoutSession{}, errors.New("no such session")
	}
	return s.StripeCheckoutSession, nil
}

func (f *fakeStripe) GetSubscription(ctx context.Context, id string) (StripeSubscription, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "get_subscription")
	s, ok := f.subs[id]
	if !ok {
		return StripeSubscription{}, errors.New("no such subscription")
	}
	return s.StripeSubscription, nil
}

func (f *fakeStripe) UpdateSubscriptionPrice(ctx context.Context, subscriptionID, itemID, priceID, proration, payment string) (StripeSubscription, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	sub := f.subs[subscriptionID]
	if f.failUpgrade {
		out := sub.StripeSubscription
		out.HasPendingUpdate = true
		return out, nil
	}
	sub.PriceID = priceID
	inv := StripeInvoice{ID: f.id("in"), SubscriptionID: sub.ID, BillingReason: "subscription_update", Paid: true, Status: "paid"}
	f.invoices[inv.ID] = inv
	sub.LatestInvoiceID = inv.ID
	return sub.StripeSubscription, nil
}

func (f *fakeStripe) SetCancelAtPeriodEnd(ctx context.Context, subscriptionID string, cancel bool) (StripeSubscription, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	sub := f.subs[subscriptionID]
	sub.CancelAtPeriodEnd = cancel
	return sub.StripeSubscription, nil
}

func (f *fakeStripe) ScheduleNextPeriodPrice(ctx context.Context, sub StripeSubscription, nextPriceID string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.subs[sub.ID]
	if s.ScheduleID == "" {
		s.ScheduleID = f.id("sub_sched")
	}
	f.schedules[s.ScheduleID] = nextPriceID
	return s.ScheduleID, nil
}

func (f *fakeStripe) ReleaseSchedule(ctx context.Context, scheduleID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.schedules, scheduleID)
	for _, s := range f.subs {
		if s.ScheduleID == scheduleID {
			s.ScheduleID = ""
		}
	}
	return nil
}

func (f *fakeStripe) GetInvoice(ctx context.Context, id string) (StripeInvoice, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failNextInvoiceRead {
		f.failNextInvoiceRead = false
		return StripeInvoice{}, errors.New("stripe unavailable")
	}
	inv, ok := f.invoices[id]
	if !ok {
		return StripeInvoice{}, errors.New("no such invoice")
	}
	return inv, nil
}

func (f *fakeStripe) GetCharge(ctx context.Context, id string) (StripeCharge, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.charges[id], nil
}

func (f *fakeStripe) GetPrice(ctx context.Context, id string) (StripePrice, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.prices[id]
	if !ok {
		return StripePrice{}, errors.New("No such price")
	}
	return p, nil
}

func (f *fakeStripe) CreatePortalSession(ctx context.Context, customerID, returnURL string) (string, error) {
	return "https://billing.stripe.test/session/" + customerID, nil
}
