package billing

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

const (
	testOrg  = "0194f1c2-7a00-7000-8000-000000000001"
	testSub  = `"sub_01h04vsc0qhwtsbsxh3422wjs4"`
	testCtm  = `"ctm_01h04vsc0qhwtsbsxh3422wjs4"`
	testPri  = `"pri_01h04vsc0qhwtsbsxh3422wjs4"`
	testTxn  = `"txn_01h04vsc0qhwtsbsxh3422wjs4"`
	validSub = `{"id":` + testSub + `,"status":"active","customer_id":` + testCtm + `,
		"custom_data":{"org_id":"` + testOrg + `","other":1},"items":[{"price":{"id":` + testPri + `}}],
		"current_billing_period":{"starts_at":"2026-12-01T00:00:00Z","ends_at":"2027-01-01T00:00:00Z"},
		"scheduled_change":{"action":"cancel","effective_at":"2027-01-01T00:00:00Z"},
		"updated_at":"2026-12-25T10:00:00.5Z"}`
	validTxn = `{"id":` + testTxn + `,"status":"completed","subscription_id":` + testSub + `,"custom_data":null,
		"currency_code":"USD","invoice_number":"325-10566","billed_at":"2026-12-25T10:00:00Z","updated_at":"2026-12-25T10:00:01Z",
		"details":{"totals":{"grand_total":"2900"}}}`
	validAdj = `{"id":"adj_01h04vsc0qhwtsbsxh3422wjs4","transaction_id":` + testTxn + `,"action":"refund","status":"approved",
		"currency_code":"USD","totals":{"total":"2900"},"updated_at":"2026-12-26T10:00:00Z"}`
)

func TestParseEvent(t *testing.T) {
	ev, err := ParseEvent([]byte(`{"event_id":"evt_01h04vsc0qhwtsbsxh3422wjs4","event_type":"subscription.created","occurred_at":"2026-12-25T10:00:00Z","notification_id":"ntf_x","data":{}}`))
	if err != nil || ev.Type != "subscription.created" || ev.OccurredAt.IsZero() || string(ev.Data) != "{}" {
		t.Fatalf("ParseEvent = %+v, %v", ev, err)
	}
	if ev.Simulated() {
		t.Error("a real event reads as simulated")
	}
	sim, err := ParseEvent([]byte(`{"event_id":"ntfsimevt_01map7v94g1stxhhph93c7dshn","event_type":"subscription.created","occurred_at":"2026-12-25T10:00:00Z","data":{}}`))
	if err != nil || !sim.Simulated() {
		t.Fatalf("simulated event = %+v, %v", sim, err)
	}
	for name, body := range map[string]string{
		"not json":     `{`,
		"bad id":       `{"event_id":"evt_X","event_type":"a.b","occurred_at":"2026-12-25T10:00:00Z","data":{}}`,
		"bad type":     `{"event_id":"evt_01h04vsc0qhwtsbsxh3422wjs4","event_type":"DROP TABLE","occurred_at":"2026-12-25T10:00:00Z","data":{}}`,
		"no time":      `{"event_id":"evt_01h04vsc0qhwtsbsxh3422wjs4","event_type":"a.b","data":{}}`,
		"data not obj": `{"event_id":"evt_01h04vsc0qhwtsbsxh3422wjs4","event_type":"a.b","occurred_at":"2026-12-25T10:00:00Z","data":[]}`,
	} {
		if _, err := ParseEvent([]byte(body)); !errors.Is(err, ErrBadEvent) {
			t.Errorf("%s: err = %v, want ErrBadEvent", name, err)
		}
	}
}

func TestParseSubscription(t *testing.T) {
	s, err := ParseSubscription([]byte(validSub))
	if err != nil {
		t.Fatal(err)
	}
	if s.OrgID != uuid.MustParse(testOrg) || s.Status != "active" || s.PriceID != strings.Trim(testPri, `"`) ||
		s.PeriodEnd.IsZero() || s.CancelAt.IsZero() || s.UpdatedAt.Nanosecond() == 0 {
		t.Errorf("ParseSubscription = %+v", s)
	}
	for name, edit := range map[string][2]string{
		"no org":        {`"org_id":"` + testOrg + `",`, ``},
		"bad org":       {testOrg, "not-a-uuid"},
		"bad status":    {`"status":"active"`, `"status":"gold"`},
		"bad customer":  {testCtm, `"ctm_x"`},
		"two prices":    {`[{"price":{"id":` + testPri + `}}]`, `[{"price":{"id":` + testPri + `}},{"price":{"id":` + testPri + `}}]`},
		"no updated_at": {`"updated_at":"2026-12-25T10:00:00.5Z"`, `"updated_at":null`},
	} {
		if _, err := ParseSubscription([]byte(strings.Replace(validSub, edit[0], edit[1], 1))); !errors.Is(err, ErrBadEvent) {
			t.Errorf("%s: err = %v, want ErrBadEvent", name, err)
		}
	}
}

func TestParseTransactionAndAdjustment(t *testing.T) {
	tx, err := ParseTransaction([]byte(validTxn))
	if err != nil || tx.TotalMinor != 2900 || tx.OrgID != uuid.Nil || tx.InvoiceNumber != "325-10566" || tx.BilledAt.IsZero() {
		t.Fatalf("ParseTransaction = %+v, %v", tx, err)
	}
	for name, edit := range map[string][2]string{
		"decimal total": {`"2900"`, `"29.00"`},
		"bad currency":  {`"USD"`, `"usd"`},
		"bad status":    {`"completed"`, `"stolen"`},
	} {
		if _, err := ParseTransaction([]byte(strings.Replace(validTxn, edit[0], edit[1], 1))); !errors.Is(err, ErrBadEvent) {
			t.Errorf("transaction %s: err = %v, want ErrBadEvent", name, err)
		}
	}
	adj, err := ParseAdjustment([]byte(validAdj))
	if err != nil || adj.Action != "refund" || adj.TotalMinor != 2900 {
		t.Fatalf("ParseAdjustment = %+v, %v", adj, err)
	}
	if _, err := ParseAdjustment([]byte(strings.Replace(validAdj, `"refund"`, `"Refund!"`, 1))); !errors.Is(err, ErrBadEvent) {
		t.Errorf("adjustment bad action: err = %v", err)
	}
}
