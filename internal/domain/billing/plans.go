// Package billing holds the plan and entitlement rules (ADR-0019) and the
// Paddle adapter. It decides nothing about who may call what; tenancy,
// staffroles and the worker authorize and persist.
package billing

import (
	"time"

	"github.com/google/uuid"
)

// Grace periods (ADR-0019 §3–§4).
const (
	// PaymentGrace is how long a past-due subscription keeps its plan.
	PaymentGrace = 14 * 24 * time.Hour
	// QuotaGrace is how long publishing continues after a month's activations pass the limit.
	QuotaGrace = 7 * 24 * time.Hour
)

// FreePlan is the code an organization without a subscription is on.
const FreePlan = "free"

// Plan is one immutable plan version.
type Plan struct {
	ID                 uuid.UUID
	Code               string
	Version            int
	Name               string
	PriceCents         int
	MaxApps            int
	MonthlyActivations int
	Seats              int
	RetentionDays      int
	ProviderPriceID    string
	Published          bool
	ProposedBy         uuid.UUID
	ApprovedBy         uuid.UUID
	CreatedAt          time.Time
	PublishedAt        time.Time
}

// Subscription statuses as Paddle names them.
const (
	StatusActive   = "active"
	StatusTrialing = "trialing"
	StatusPastDue  = "past_due"
	StatusPaused   = "paused"
	StatusCanceled = "canceled"
)

// Subscription is an organization's subscription as Paddle last reported it.
type Subscription struct {
	Plan                   Plan
	Status                 string
	ProviderSubscriptionID string
	ProviderCustomerID     string
	PeriodStart, PeriodEnd time.Time
	PastDueSince           time.Time
	CancelAt               time.Time
}

// Paying reports whether s still gives its own plan at now: active, trialing,
// or past due within PaymentGrace.
func (s Subscription) Paying(now time.Time) bool {
	switch s.Status {
	case StatusActive, StatusTrialing:
		return true
	case StatusPastDue:
		return now.Before(s.PastDueSince.Add(PaymentGrace))
	}
	return false
}

// Effective is the plan whose limits apply at now: the subscription's while
// it is paying, else free.
func Effective(sub *Subscription, free Plan, now time.Time) Plan {
	if sub != nil && sub.Paying(now) {
		return sub.Plan
	}
	return free
}

// Quota is one month's healthy activations against a plan's limit.
type Quota struct {
	Month time.Time
	Used  int64
	Limit int
	// OverSince is when the ledger passed the limit; zero while it hasn't.
	OverSince time.Time
}

// RestrictedAt is when new deployments stop being accepted this month:
// QuotaGrace after the limit was passed. Zero means not restricted.
func (q Quota) RestrictedAt() time.Time {
	if q.OverSince.IsZero() {
		return time.Time{}
	}
	return q.OverSince.Add(QuotaGrace)
}

// Restricted reports whether new deployments are refused at now.
func (q Quota) Restricted(now time.Time) bool {
	at := q.RestrictedAt()
	return !at.IsZero() && !now.Before(at)
}

// MonthOf is the first day of t's UTC month, the ledger's month key.
func MonthOf(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}
