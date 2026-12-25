package billing

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ErrBadEvent means a verified webhook body or entity isn't one we can use.
// Its text is safe to store and show to staff: it names fields, never values.
var ErrBadEvent = errors.New("unusable billing event")

// MaxWebhookBytes bounds a webhook body (ADR-0019 §6).
const MaxWebhookBytes = 1 << 20

var (
	eventIDPattern      = regexp.MustCompile(`^(evt|ntfsimevt)_[a-z0-9]{26}$`)
	eventTypePattern    = regexp.MustCompile(`^[a-z_]{1,32}\.[a-z_]{1,32}$`)
	subscriptionPattern = regexp.MustCompile(`^sub_[a-z0-9]{26}$`)
	customerPattern     = regexp.MustCompile(`^ctm_[a-z0-9]{26}$`)
	transactionPattern  = regexp.MustCompile(`^txn_[a-z0-9]{26}$`)
	adjustmentPattern   = regexp.MustCompile(`^adj_[a-z0-9]{26}$`)
	pricePattern        = regexp.MustCompile(`^pri_[a-z0-9]{26}$`)
	currencyPattern     = regexp.MustCompile(`^[A-Z]{3}$`)
	codePattern         = regexp.MustCompile(`^[a-z_]{1,32}$`)
)

var (
	subscriptionStatuses = []string{StatusActive, StatusTrialing, StatusPastDue, StatusPaused, StatusCanceled}
	transactionStatuses  = []string{"draft", "ready", "billed", "paid", "completed", "canceled", "past_due"}
)

// Event is a webhook delivery's envelope; Data is the entity it carries.
type Event struct {
	ID         string
	Type       string
	OccurredAt time.Time
	Data       json.RawMessage
}

// Simulated reports whether Paddle's simulation tools sent the event.
func (e Event) Simulated() bool { return strings.HasPrefix(e.ID, "ntfsimevt_") }

// ParseEvent reads a verified webhook body.
func ParseEvent(body []byte) (Event, error) {
	var raw struct {
		EventID    string          `json:"event_id"`
		EventType  string          `json:"event_type"`
		OccurredAt time.Time       `json:"occurred_at"`
		Data       json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return Event{}, fmt.Errorf("%w: not a JSON event", ErrBadEvent)
	}
	switch {
	case !eventIDPattern.MatchString(raw.EventID):
		return Event{}, fmt.Errorf("%w: event_id", ErrBadEvent)
	case !eventTypePattern.MatchString(raw.EventType):
		return Event{}, fmt.Errorf("%w: event_type", ErrBadEvent)
	case raw.OccurredAt.IsZero():
		return Event{}, fmt.Errorf("%w: occurred_at", ErrBadEvent)
	case len(raw.Data) == 0 || raw.Data[0] != '{':
		return Event{}, fmt.Errorf("%w: data", ErrBadEvent)
	}
	return Event{ID: raw.EventID, Type: raw.EventType, OccurredAt: raw.OccurredAt, Data: raw.Data}, nil
}

// SubscriptionUpdate is the part of a Paddle subscription entity we keep.
type SubscriptionUpdate struct {
	ID, CustomerID, Status, PriceID string
	OrgID                           uuid.UUID
	PeriodStart, PeriodEnd          time.Time
	// CancelAt is when a scheduled cancellation takes effect; zero if none.
	CancelAt  time.Time
	UpdatedAt time.Time
}

// ParseSubscription reads a subscription entity, from a webhook or the API.
// The organization comes from custom_data.org_id, which checkout sets.
func ParseSubscription(data []byte) (SubscriptionUpdate, error) {
	var raw struct {
		ID         string     `json:"id"`
		Status     string     `json:"status"`
		CustomerID string     `json:"customer_id"`
		CustomData customData `json:"custom_data"`
		Items      []struct {
			Price struct {
				ID string `json:"id"`
			} `json:"price"`
		} `json:"items"`
		Period *struct {
			StartsAt time.Time `json:"starts_at"`
			EndsAt   time.Time `json:"ends_at"`
		} `json:"current_billing_period"`
		Scheduled *struct {
			Action      string    `json:"action"`
			EffectiveAt time.Time `json:"effective_at"`
		} `json:"scheduled_change"`
		UpdatedAt time.Time `json:"updated_at"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return SubscriptionUpdate{}, fmt.Errorf("%w: not a subscription", ErrBadEvent)
	}
	out := SubscriptionUpdate{ID: raw.ID, CustomerID: raw.CustomerID, Status: raw.Status, UpdatedAt: raw.UpdatedAt}
	switch {
	case !subscriptionPattern.MatchString(raw.ID):
		return out, fmt.Errorf("%w: subscription id", ErrBadEvent)
	case !customerPattern.MatchString(raw.CustomerID):
		return out, fmt.Errorf("%w: subscription customer_id", ErrBadEvent)
	case !slices.Contains(subscriptionStatuses, raw.Status):
		return out, fmt.Errorf("%w: subscription status", ErrBadEvent)
	case len(raw.Items) != 1 || !pricePattern.MatchString(raw.Items[0].Price.ID):
		return out, fmt.Errorf("%w: subscription must have exactly one catalog price", ErrBadEvent)
	case raw.UpdatedAt.IsZero():
		return out, fmt.Errorf("%w: subscription updated_at", ErrBadEvent)
	case raw.CustomData.OrgID == uuid.Nil:
		return out, fmt.Errorf("%w: subscription custom_data.org_id", ErrBadEvent)
	}
	out.PriceID, out.OrgID = raw.Items[0].Price.ID, raw.CustomData.OrgID
	if raw.Period != nil {
		out.PeriodStart, out.PeriodEnd = raw.Period.StartsAt, raw.Period.EndsAt
	}
	if raw.Scheduled != nil && raw.Scheduled.Action == "cancel" {
		out.CancelAt = raw.Scheduled.EffectiveAt
	}
	return out, nil
}

// TransactionUpdate is the part of a Paddle transaction we list as an invoice.
type TransactionUpdate struct {
	ID, SubscriptionID, Status, Currency, InvoiceNumber string
	// OrgID is uuid.Nil when custom_data doesn't name one (renewals made by Paddle carry the subscription's).
	OrgID      uuid.UUID
	TotalMinor int64
	BilledAt   time.Time
	UpdatedAt  time.Time
}

// ParseTransaction reads a transaction entity.
func ParseTransaction(data []byte) (TransactionUpdate, error) {
	var raw struct {
		ID             string     `json:"id"`
		Status         string     `json:"status"`
		SubscriptionID *string    `json:"subscription_id"`
		CustomData     customData `json:"custom_data"`
		Currency       string     `json:"currency_code"`
		InvoiceNumber  *string    `json:"invoice_number"`
		BilledAt       *time.Time `json:"billed_at"`
		UpdatedAt      time.Time  `json:"updated_at"`
		Details        struct {
			Totals struct {
				GrandTotal string `json:"grand_total"`
			} `json:"totals"`
		} `json:"details"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return TransactionUpdate{}, fmt.Errorf("%w: not a transaction", ErrBadEvent)
	}
	out := TransactionUpdate{ID: raw.ID, Status: raw.Status, Currency: raw.Currency, OrgID: raw.CustomData.OrgID, UpdatedAt: raw.UpdatedAt}
	if raw.SubscriptionID != nil {
		out.SubscriptionID = *raw.SubscriptionID
	}
	if raw.InvoiceNumber != nil {
		out.InvoiceNumber = *raw.InvoiceNumber
	}
	if raw.BilledAt != nil {
		out.BilledAt = *raw.BilledAt
	}
	total, err := minorUnits(raw.Details.Totals.GrandTotal)
	switch {
	case !transactionPattern.MatchString(raw.ID):
		return out, fmt.Errorf("%w: transaction id", ErrBadEvent)
	case !slices.Contains(transactionStatuses, raw.Status):
		return out, fmt.Errorf("%w: transaction status", ErrBadEvent)
	case out.SubscriptionID != "" && !subscriptionPattern.MatchString(out.SubscriptionID):
		return out, fmt.Errorf("%w: transaction subscription_id", ErrBadEvent)
	case !currencyPattern.MatchString(raw.Currency):
		return out, fmt.Errorf("%w: transaction currency_code", ErrBadEvent)
	case err != nil:
		return out, fmt.Errorf("%w: transaction details.totals.grand_total", ErrBadEvent)
	case len(out.InvoiceNumber) > 64:
		return out, fmt.Errorf("%w: transaction invoice_number", ErrBadEvent)
	case raw.UpdatedAt.IsZero():
		return out, fmt.Errorf("%w: transaction updated_at", ErrBadEvent)
	}
	out.TotalMinor = total
	return out, nil
}

// AdjustmentUpdate is a refund, credit or chargeback on a transaction.
type AdjustmentUpdate struct {
	ID, TransactionID, Action, Status, Currency string
	TotalMinor                                  int64
	UpdatedAt                                   time.Time
}

// ParseAdjustment reads an adjustment entity.
func ParseAdjustment(data []byte) (AdjustmentUpdate, error) {
	var raw struct {
		ID            string `json:"id"`
		TransactionID string `json:"transaction_id"`
		Action        string `json:"action"`
		Status        string `json:"status"`
		Currency      string `json:"currency_code"`
		Totals        struct {
			Total string `json:"total"`
		} `json:"totals"`
		UpdatedAt time.Time `json:"updated_at"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return AdjustmentUpdate{}, fmt.Errorf("%w: not an adjustment", ErrBadEvent)
	}
	out := AdjustmentUpdate{ID: raw.ID, TransactionID: raw.TransactionID, Action: raw.Action, Status: raw.Status, Currency: raw.Currency, UpdatedAt: raw.UpdatedAt}
	total, err := minorUnits(raw.Totals.Total)
	switch {
	case !adjustmentPattern.MatchString(raw.ID):
		return out, fmt.Errorf("%w: adjustment id", ErrBadEvent)
	case !transactionPattern.MatchString(raw.TransactionID):
		return out, fmt.Errorf("%w: adjustment transaction_id", ErrBadEvent)
	case !codePattern.MatchString(raw.Action) || !codePattern.MatchString(raw.Status):
		return out, fmt.Errorf("%w: adjustment action or status", ErrBadEvent)
	case !currencyPattern.MatchString(raw.Currency):
		return out, fmt.Errorf("%w: adjustment currency_code", ErrBadEvent)
	case err != nil:
		return out, fmt.Errorf("%w: adjustment totals.total", ErrBadEvent)
	case raw.UpdatedAt.IsZero():
		return out, fmt.Errorf("%w: adjustment updated_at", ErrBadEvent)
	}
	out.TotalMinor = total
	return out, nil
}

// customData reads the org_id we put in custom_data at checkout; anything
// else in it, or a null, is ignored.
type customData struct{ OrgID uuid.UUID }

func (c *customData) UnmarshalJSON(b []byte) error {
	if bytes.Equal(b, []byte("null")) {
		return nil
	}
	var raw struct {
		OrgID string `json:"org_id"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	if raw.OrgID != "" {
		id, err := uuid.Parse(raw.OrgID)
		if err != nil {
			return err
		}
		c.OrgID = id
	}
	return nil
}

// minorUnits reads Paddle's amounts: integers in the currency's lowest unit, as strings.
func minorUnits(s string) (int64, error) {
	if s == "" || len(s) > 18 {
		return 0, errors.New("bad amount")
	}
	return strconv.ParseInt(s, 10, 64)
}

// EventArgs is the worker job that processes one stored webhook event.
type EventArgs struct {
	EventID string `json:"event_id"`
}

// Kind names the job.
func (EventArgs) Kind() string { return "billing_event" }
