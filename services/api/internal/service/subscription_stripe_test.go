package service

import (
	"testing"
	"time"
)

func TestParseStripeSubscriptionHandlesItemPeriods(t *testing.T) {
	// Newer API versions report the period on the subscription item.
	sub, err := parseStripeSubscription([]byte(`{"id":"sub_1","status":"active","customer":"cus_1",
		"latest_invoice":{"id":"in_1"},"schedule":"sub_sched_1","pending_update":null,"metadata":{"subscription_public_id":"sub_x"},
		"items":{"data":[{"id":"si_1","current_period_start":1767225600,"current_period_end":1769904000,"price":{"id":"price_1"}}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if sub.PriceID != "price_1" || sub.ItemID != "si_1" || sub.LatestInvoiceID != "in_1" || sub.ScheduleID != "sub_sched_1" ||
		sub.HasPendingUpdate || !sub.CurrentPeriodStart.Equal(time.Unix(1767225600, 0)) || sub.Metadata["subscription_public_id"] != "sub_x" {
		t.Fatalf("parsed %+v", sub)
	}
	pending, err := parseStripeSubscription([]byte(`{"id":"sub_2","current_period_start":1,"current_period_end":2,"pending_update":{"expires_at":3},"items":{"data":[]}}`))
	if err != nil || !pending.HasPendingUpdate || pending.CurrentPeriodEnd.Unix() != 2 {
		t.Fatalf("parsed %+v, %v", pending, err)
	}
}

func TestParseStripeInvoiceSkipsProrationsAndReadsParent(t *testing.T) {
	inv, err := parseStripeInvoice([]byte(`{"id":"in_1","status":"paid","billing_reason":"subscription_update",
		"parent":{"subscription_details":{"subscription":"sub_9"}},
		"lines":{"data":[
		  {"proration":true,"period":{"start":10,"end":20},"price":{"id":"price_old"}},
		  {"proration":false,"period":{"start":100,"end":200},"price":{"id":"price_new"}}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !inv.Paid || inv.SubscriptionID != "sub_9" || len(inv.PriceIDs) != 1 || inv.PriceIDs[0] != "price_new" || inv.PeriodStart.Unix() != 100 {
		t.Fatalf("parsed %+v", inv)
	}
}
