package tenancy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/riverqueue/river"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/domain/billing"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// Billing operations (ADR-0019). Members only: API tokens never touch billing.
var (
	needBillingRead   = need{perm: authz.BillingRead}
	needBillingManage = need{perm: authz.BillingManage}
	needOrgRead       = need{perm: authz.OrgRead}
)

// usageMonths is how many months of activations the billing page shows, this one included.
const usageMonths = 12

// Billing is what the billing page shows.
type Billing struct {
	// Plan is the effective plan now; Subscription is nil on Free.
	Plan         billing.Plan
	Subscription *billing.Subscription
	Quota        billing.Quota
	Apps, Seats  int
	History      []MonthUsage
	Invoices     []Invoice
	// CheckoutAvailable is false while Paddle isn't configured.
	CheckoutAvailable bool
}

// MonthUsage is one month's healthy activations.
type MonthUsage struct {
	Month       time.Time
	Activations int64
}

// Invoice is a paid, completed or past-due Paddle transaction.
type Invoice struct {
	ID, Status, Currency, Number string
	TotalMinor                   int64
	BilledAt                     time.Time
}

// ListPlans returns the plans on sale now (any member). Not paged: the catalog
// is a few fixed plans (the query caps it).
func (s *Service) ListPlans(ctx context.Context, identityID, orgID uuid.UUID) ([]billing.Plan, error) {
	var out []billing.Plan
	err := s.as(ctx, IdentityActor(identityID), orgID, needOrgRead, "billing.plans", func(q *tenantstore.Queries, _ member) error {
		rows, err := q.CurrentPlans(ctx)
		if err != nil {
			return fmt.Errorf("current plans: %w", err)
		}
		for _, r := range rows {
			out = append(out, planOf(r))
		}
		return nil
	})
	return out, err
}

// GetBilling returns the organization's plan, subscription, usage and invoices.
func (s *Service) GetBilling(ctx context.Context, identityID, orgID uuid.UUID) (Billing, error) {
	out := Billing{CheckoutAvailable: s.pay != nil}
	err := s.as(ctx, IdentityActor(identityID), orgID, needBillingRead, "billing.read", func(q *tenantstore.Queries, _ member) error {
		now := time.Now()
		var err error
		if out.Plan, out.Subscription, err = entitlement(ctx, q, orgID, now); err != nil {
			return err
		}
		if out.Quota, err = quota(ctx, q, orgID, out.Plan, now); err != nil {
			return err
		}
		apps, err := q.CountApps(ctx, orgID)
		if err != nil {
			return fmt.Errorf("count apps: %w", err)
		}
		seats, err := q.CountSeats(ctx, orgID)
		if err != nil {
			return fmt.Errorf("count seats: %w", err)
		}
		out.Apps, out.Seats = int(apps), int(seats)
		since := out.Quota.Month.AddDate(0, 1-usageMonths, 0)
		months, err := q.ActivationsByMonth(ctx, tenantstore.ActivationsByMonthParams{OrgID: orgID, Since: pgtype.Date{Time: since, Valid: true}})
		if err != nil {
			return fmt.Errorf("activations by month: %w", err)
		}
		for _, m := range months {
			out.History = append(out.History, MonthUsage{Month: m.Month.Time, Activations: m.Activations})
		}
		invoices, err := q.ListInvoices(ctx, orgID)
		if err != nil {
			return fmt.Errorf("list invoices: %w", err)
		}
		for _, t := range invoices {
			out.Invoices = append(out.Invoices, Invoice{ID: t.ProviderTransactionID, Status: t.Status, Currency: t.Currency,
				Number: t.InvoiceNumber.String, TotalMinor: t.TotalMinor, BilledAt: t.BilledAt.Time})
		}
		return nil
	})
	return out, err
}

// Usage is the organization's usage this month against its plan, for every
// member: no invoices, subscription IDs or payment details.
type Usage struct {
	Plan        billing.Plan
	Quota       billing.Quota
	Apps, Seats int
	ByApp       []AppActivations
	ByDay       []DayActivations
	// ResetsAt is when the month's activations start again from zero (the next UTC month).
	ResetsAt time.Time
}

// DayActivations is one UTC day's activations this month.
type DayActivations struct {
	Day         time.Time
	Activations int64
}

// AppActivations is one app's healthy activations this month.
type AppActivations struct {
	AppID       uuid.UUID
	Activations int64
}

// GetUsage returns this month's usage against the plan to any member (ADR-0019 §7, founder 2026-12-25).
func (s *Service) GetUsage(ctx context.Context, identityID, orgID uuid.UUID) (Usage, error) {
	var out Usage
	err := s.as(ctx, IdentityActor(identityID), orgID, needOrgRead, "billing.usage", func(q *tenantstore.Queries, _ member) error {
		now := time.Now()
		var err error
		if out.Plan, _, err = entitlement(ctx, q, orgID, now); err != nil {
			return err
		}
		if out.Quota, err = quota(ctx, q, orgID, out.Plan, now); err != nil {
			return err
		}
		out.ResetsAt = out.Quota.Month.AddDate(0, 1, 0)
		apps, err := q.CountApps(ctx, orgID)
		if err != nil {
			return fmt.Errorf("count apps: %w", err)
		}
		seats, err := q.CountSeats(ctx, orgID)
		if err != nil {
			return fmt.Errorf("count seats: %w", err)
		}
		out.Apps, out.Seats = int(apps), int(seats)
		rows, err := q.ActivationsByApp(ctx, tenantstore.ActivationsByAppParams{OrgID: orgID, Month: pgtype.Date{Time: out.Quota.Month, Valid: true}})
		if err != nil {
			return fmt.Errorf("activations by app: %w", err)
		}
		for _, r := range rows {
			out.ByApp = append(out.ByApp, AppActivations{AppID: r.AppID, Activations: r.Activations})
		}
		days, err := q.ActivationsByDay(ctx, tenantstore.ActivationsByDayParams{OrgID: orgID, Month: pgtype.Date{Time: out.Quota.Month, Valid: true}})
		if err != nil {
			return fmt.Errorf("activations by day: %w", err)
		}
		for _, r := range days {
			out.ByDay = append(out.ByDay, DayActivations{Day: r.Day.Time, Activations: r.Activations})
		}
		return nil
	})
	return out, err
}

// StartCheckout returns a Paddle checkout URL for planCode. An organization
// with a paying subscription changes plan instead. The plan only takes
// effect when Paddle's signed webhook says so.
func (s *Service) StartCheckout(ctx context.Context, identityID, orgID uuid.UUID, planCode string) (string, error) {
	var url string
	err := s.paid(ctx, identityID, orgID, "billing.checkout", func(q *tenantstore.Queries, sub *billing.Subscription) error {
		if sub != nil && sub.Paying(time.Now()) {
			return fmt.Errorf("%w: this organization already has a subscription; change its plan instead", ErrConflict)
		}
		plan, err := buyable(ctx, q, planCode)
		if err != nil {
			return err
		}
		url, err = s.pay.Checkout(ctx, plan.ProviderPriceID, orgID)
		return err
	})
	return url, err
}

// ChangePlan moves a paying subscription to planCode's current version, prorated.
func (s *Service) ChangePlan(ctx context.Context, identityID, orgID uuid.UUID, planCode string) error {
	return s.paid(ctx, identityID, orgID, "billing.change_plan", func(q *tenantstore.Queries, sub *billing.Subscription) error {
		if sub == nil || !sub.Paying(time.Now()) {
			return fmt.Errorf("%w: there is no subscription to change; start a checkout", ErrConflict)
		}
		plan, err := buyable(ctx, q, planCode)
		if err != nil {
			return err
		}
		if plan.ID == sub.Plan.ID {
			return fmt.Errorf("%w: already on this plan", ErrConflict)
		}
		return s.pay.ChangePlan(ctx, sub.ProviderSubscriptionID, plan.ProviderPriceID)
	})
}

// BillingPortal returns a short-lived link to Paddle's customer portal
// (cancel, payment method, invoices).
func (s *Service) BillingPortal(ctx context.Context, identityID, orgID uuid.UUID) (string, error) {
	var url string
	err := s.paid(ctx, identityID, orgID, "billing.portal", func(_ *tenantstore.Queries, sub *billing.Subscription) error {
		if sub == nil {
			return fmt.Errorf("%w: this organization has never subscribed", ErrConflict)
		}
		var err error
		url, err = s.pay.Portal(ctx, sub.ProviderCustomerID, sub.ProviderSubscriptionID)
		return err
	})
	return url, err
}

// InvoiceURL returns a short-lived link to one of the organization's invoices.
func (s *Service) InvoiceURL(ctx context.Context, identityID, orgID uuid.UUID, transactionID string) (string, error) {
	if s.pay == nil {
		return "", billing.ErrUnavailable
	}
	var url string
	err := s.as(ctx, IdentityActor(identityID), orgID, needBillingRead, "billing.invoice", func(q *tenantstore.Queries, _ member) error {
		ok, err := q.InvoiceExists(ctx, tenantstore.InvoiceExistsParams{OrgID: orgID, TransactionID: transactionID})
		if err != nil {
			return fmt.Errorf("invoice exists: %w", err)
		}
		if !ok {
			return ErrNotFound
		}
		url, err = s.pay.InvoiceURL(ctx, transactionID)
		return err
	})
	return url, err
}

// paid runs a billing.manage action that calls Paddle, with the
// organization's subscription, and audits it.
func (s *Service) paid(ctx context.Context, identityID, orgID uuid.UUID, action string, fn func(q *tenantstore.Queries, sub *billing.Subscription) error) error {
	if s.pay == nil {
		return fmt.Errorf("%w: checkout isn't connected to Paddle on this server yet", billing.ErrUnavailable)
	}
	return s.as(ctx, IdentityActor(identityID), orgID, needBillingManage, action, func(q *tenantstore.Queries, m member) error {
		_, sub, err := entitlement(ctx, q, orgID, time.Now())
		if err != nil {
			return err
		}
		if err := fn(q, sub); err != nil {
			return err
		}
		return audit(ctx, q, m, action, "success", "organization", orgID)
	})
}

// buyable is the current version of a paid plan that has a Paddle price.
func buyable(ctx context.Context, q *tenantstore.Queries, code string) (billing.Plan, error) {
	row, err := q.CurrentPlan(ctx, code)
	if errors.Is(err, pgx.ErrNoRows) {
		return billing.Plan{}, fmt.Errorf("%w: no plan %q", ErrInvalidArgument, code)
	}
	if err != nil {
		return billing.Plan{}, fmt.Errorf("current plan: %w", err)
	}
	p := planOf(row)
	if p.PriceCents == 0 {
		return p, fmt.Errorf("%w: the %s plan is free; cancel the subscription in the billing portal to move to it", ErrInvalidArgument, p.Name)
	}
	if p.ProviderPriceID == "" {
		return p, fmt.Errorf("%w: the %s plan has no Paddle price yet; billing staff attach it under Finance", billing.ErrUnavailable, p.Name)
	}
	return p, nil
}

// RecordBillingEvent stores a verified webhook delivery once by its event ID
// and queues its processing in the same transaction (ADR-0019 §6).
func (s *Service) RecordBillingEvent(ctx context.Context, ev billing.Event, body []byte) error {
	if !json.Valid(body) {
		return billing.ErrBadEvent
	}
	return pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		err := tenantstore.New(tx).InsertBillingEvent(ctx, tenantstore.InsertBillingEventParams{
			EventID: ev.ID, EventType: ev.Type, OccurredAt: pgtype.Timestamptz{Time: ev.OccurredAt, Valid: true}, Payload: body,
		})
		if err != nil {
			return fmt.Errorf("insert billing event: %w", err)
		}
		_, err = s.jobs.InsertTx(ctx, tx, billing.EventArgs{EventID: ev.ID}, &river.InsertOpts{UniqueOpts: river.UniqueOpts{ByArgs: true}})
		if err != nil {
			return fmt.Errorf("queue billing event: %w", err)
		}
		return nil
	})
}
