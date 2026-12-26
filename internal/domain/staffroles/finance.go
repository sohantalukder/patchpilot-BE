package staffroles

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/domain/billing"
	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/store/staffstore"
)

// Staff finance (ADR-0019 §7). Billing staff change plans and retry events;
// staff admins may also read. Nothing here changes a subscription, moves
// money or reads names, emails, payloads or payment data.
var financeReaders = []Role{Billing, StaffAdmin}

var (
	planCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,31}$`)
	pricePattern    = regexp.MustCompile(`^pri_[a-z0-9]{26}$`)
	eventPattern    = regexp.MustCompile(`^(evt|ntfsimevt)_[a-z0-9]{26}$`)
)

// NewPlan is a proposed plan version's terms.
type NewPlan struct {
	Code, Name, ProviderPriceID                                   string
	PriceCents, MaxApps, MonthlyActivations, Seats, RetentionDays int
}

// SubscriptionState is one organization's subscription, without anything about who they are.
type SubscriptionState struct {
	OrgID                             uuid.UUID
	PlanCode                          string
	PlanVersion, PriceCents           int
	Status                            string
	PeriodEnd, PastDueSince, CancelAt time.Time
	UpdatedAt                         time.Time
}

// Adjustment is a refund, credit or chargeback Paddle reported.
type Adjustment struct {
	OrgID                                       uuid.UUID
	ID, TransactionID, Action, Status, Currency string
	TotalMinor                                  int64
	UpdatedAt                                   time.Time
}

// Finance is the finance overview.
type Finance struct {
	Subscriptions []SubscriptionState
	Adjustments   []Adjustment
	// ListPriceMRRCents adds the list price of active and past-due subscriptions.
	// It is an estimate: no discounts, taxes, fees, refunds or currencies.
	ListPriceMRRCents int64
	FailedEvents      int
}

// BillingEvent is a webhook event's processing state; its payload stays out of reach.
type BillingEvent struct {
	ID, Type, Status, Error             string
	Attempts                            int
	OccurredAt, ReceivedAt, ProcessedAt time.Time
}

// ListPlans returns every plan version, drafts included. Not paged: the
// catalog is a few fixed plans (the query caps it).
func (s *Service) ListPlans(ctx context.Context, actor uuid.UUID) ([]billing.Plan, error) {
	if err := s.requireAny(ctx, actor, financeReaders, "finance.plans", uuid.Nil); err != nil {
		return nil, err
	}
	rows, err := staffstore.New(s.pool).StaffListPlans(ctx)
	if err != nil {
		return nil, fmt.Errorf("list plans: %w", err)
	}
	out := make([]billing.Plan, 0, len(rows))
	for _, r := range rows {
		out = append(out, planOf(r))
	}
	return out, nil
}

// ProposePlan adds a draft version of a plan code; it takes effect only once
// another billing staff member approves it.
func (s *Service) ProposePlan(ctx context.Context, actor uuid.UUID, p NewPlan) (billing.Plan, error) {
	if err := validPlan(p); err != nil {
		return billing.Plan{}, err
	}
	if err := s.requireAny(ctx, actor, []Role{Billing}, "finance.plan_propose", uuid.Nil); err != nil {
		return billing.Plan{}, err
	}
	var out billing.Plan
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		q := staffstore.New(tx)
		row, err := q.StaffInsertPlan(ctx, staffstore.StaffInsertPlanParams{
			Code: p.Code, Name: p.Name, PriceCents: int32(p.PriceCents), MaxApps: int32(p.MaxApps), MonthlyActivations: int32(p.MonthlyActivations),
			Seats: int32(p.Seats), RetentionDays: int32(p.RetentionDays), ProviderPriceID: pgtype.Text{String: p.ProviderPriceID, Valid: p.ProviderPriceID != ""},
			ProposedBy: uuid.NullUUID{UUID: actor, Valid: true},
		})
		if err != nil {
			return fmt.Errorf("insert plan: %w", err)
		}
		out = planOf(row)
		return auditOn(ctx, q, actor, "finance.plan_propose", "success", "plan", row.ID)
	})
	return out, err
}

// ApprovePlan publishes a draft version. The approver must hold the billing
// role, must not be its proposer and must have signed in within StepUpWindow.
func (s *Service) ApprovePlan(ctx context.Context, actor uuid.UUID, authTime time.Time, planID uuid.UUID) error {
	if err := s.requireRecentAuth(ctx, actor, authTime, "finance.plan_approve", uuid.Nil); err != nil {
		return err
	}
	if err := s.requireAny(ctx, actor, []Role{Billing}, "finance.plan_approve", uuid.Nil); err != nil {
		return err
	}
	return pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		q := staffstore.New(tx)
		plan, err := q.StaffGetPlan(ctx, planID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get plan: %w", err)
		}
		if plan.Status != "draft" {
			return fmt.Errorf("%w: this version is already published", ErrInvalidArgument)
		}
		if plan.ProposedBy.UUID == actor {
			return ErrSelfApproval
		}
		if _, err := q.StaffPublishPlan(ctx, staffstore.StaffPublishPlanParams{ID: planID, ApprovedBy: uuid.NullUUID{UUID: actor, Valid: true}}); err != nil {
			return fmt.Errorf("publish plan: %w", err)
		}
		return auditOn(ctx, q, actor, "finance.plan_approve", "success", "plan", planID)
	})
}

// SetPlanPrice attaches the Paddle price to a paid plan version that has none.
// A price is set once; a different price needs a new version.
func (s *Service) SetPlanPrice(ctx context.Context, actor, planID uuid.UUID, priceID string) error {
	if !pricePattern.MatchString(priceID) {
		return fmt.Errorf("%w: a Paddle price ID looks like pri_ followed by 26 letters and digits", ErrInvalidArgument)
	}
	if err := s.requireAny(ctx, actor, []Role{Billing}, "finance.plan_price", uuid.Nil); err != nil {
		return err
	}
	return pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		q := staffstore.New(tx)
		n, err := q.StaffSetPlanPrice(ctx, staffstore.StaffSetPlanPriceParams{ID: planID, ProviderPriceID: pgtype.Text{String: priceID, Valid: true}})
		if err != nil {
			return fmt.Errorf("set plan price: %w", err)
		}
		if n == 0 {
			return fmt.Errorf("%w: no paid plan version without a price has this ID", ErrNotFound)
		}
		return auditOn(ctx, q, actor, "finance.plan_price", "success", "plan", planID)
	})
}

// FinanceOverview returns subscription states, recent adjustments and a
// list-price revenue estimate.
func (s *Service) FinanceOverview(ctx context.Context, actor uuid.UUID) (Finance, error) {
	if err := s.requireAny(ctx, actor, financeReaders, "finance.overview", uuid.Nil); err != nil {
		return Finance{}, err
	}
	q := staffstore.New(s.pool)
	subs, err := q.StaffListSubscriptions(ctx)
	if err != nil {
		return Finance{}, fmt.Errorf("list subscriptions: %w", err)
	}
	var out Finance
	for _, r := range subs {
		out.Subscriptions = append(out.Subscriptions, SubscriptionState{OrgID: r.OrgID, PlanCode: r.Code, PlanVersion: int(r.Version), PriceCents: int(r.PriceCents),
			Status: r.Status, PeriodEnd: r.PeriodEnd.Time, PastDueSince: r.PastDueSince.Time, CancelAt: r.CancelAt.Time, UpdatedAt: r.UpdatedAt.Time})
		if r.Status == billing.StatusActive || r.Status == billing.StatusPastDue {
			out.ListPriceMRRCents += int64(r.PriceCents)
		}
	}
	adjs, err := q.StaffRecentAdjustments(ctx)
	if err != nil {
		return Finance{}, fmt.Errorf("recent adjustments: %w", err)
	}
	for _, a := range adjs {
		out.Adjustments = append(out.Adjustments, Adjustment{OrgID: a.OrgID, ID: a.ProviderAdjustmentID, TransactionID: a.ProviderTransactionID,
			Action: a.Action, Status: a.Status, Currency: a.Currency, TotalMinor: a.TotalMinor, UpdatedAt: a.ProviderUpdatedAt.Time})
	}
	failed, err := q.StaffListBillingEvents(ctx, staffstore.StaffListBillingEventsParams{Status: "failed", MaxRows: 100})
	if err != nil {
		return Finance{}, fmt.Errorf("failed events: %w", err)
	}
	out.FailedEvents = len(failed)
	return out, nil
}

// ListBillingEvents returns one page of webhook events, optionally of one
// status, most recently received first, and the token for the next page.
func (s *Service) ListBillingEvents(ctx context.Context, actor uuid.UUID, status string, p paging.Request) ([]BillingEvent, string, error) {
	if !slices.Contains([]string{"", "pending", "processed", "ignored", "failed"}, status) {
		return nil, "", fmt.Errorf("%w: status must be pending, processed, ignored or failed", ErrInvalidArgument)
	}
	bt, bk, err := paging.TimeTextArgs(p.Token)
	limit, search, err := checkPage(p, 200, err)
	if err != nil {
		return nil, "", err
	}
	if err := s.requireAny(ctx, actor, financeReaders, "finance.events", uuid.Nil); err != nil {
		return nil, "", err
	}
	rows, err := staffstore.New(s.pool).StaffListBillingEvents(ctx, staffstore.StaffListBillingEventsParams{Status: status, BeforeTime: bt, BeforeKey: bk, Search: search, MaxRows: limit + 1})
	if err != nil {
		return nil, "", fmt.Errorf("list billing events: %w", err)
	}
	rows, next := paging.Trim(rows, limit, func(r staffstore.StaffListBillingEventsRow) string {
		return paging.TimeTextToken(r.ReceivedAt.Time, r.EventID)
	})
	out := make([]BillingEvent, 0, len(rows))
	for _, r := range rows {
		out = append(out, BillingEvent{ID: r.EventID, Type: r.EventType, Status: r.Status, Error: r.Error.String, Attempts: int(r.Attempts),
			OccurredAt: r.OccurredAt.Time, ReceivedAt: r.ReceivedAt.Time, ProcessedAt: r.ProcessedAt.Time})
	}
	return out, next, nil
}

// RetryBillingEvent sends a failed event back to pending; the worker's sweep picks it up within minutes.
func (s *Service) RetryBillingEvent(ctx context.Context, actor uuid.UUID, eventID string) error {
	if !eventPattern.MatchString(eventID) {
		return fmt.Errorf("%w: not a Paddle event ID", ErrInvalidArgument)
	}
	if err := s.requireAny(ctx, actor, []Role{Billing}, "finance.event_retry", uuid.Nil); err != nil {
		return err
	}
	return pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		q := staffstore.New(tx)
		n, err := q.StaffRetryBillingEvent(ctx, eventID)
		if err != nil {
			return fmt.Errorf("retry billing event: %w", err)
		}
		if n == 0 {
			return fmt.Errorf("%w: no failed event has this ID", ErrNotFound)
		}
		return auditOn(ctx, q, actor, "finance.event_retry", "success", "", uuid.Nil)
	})
}

// requireAny lets actor through if they hold one of roles; a refusal is audited.
func (s *Service) requireAny(ctx context.Context, actor uuid.UUID, roles []Role, action string, target uuid.UUID) error {
	have, err := s.Roles(ctx, actor)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(have, func(r Role) bool { return slices.Contains(roles, r) }) {
		return nil
	}
	if err := audit(ctx, staffstore.New(s.pool), actor, action, "denied", target); err != nil {
		return errors.Join(ErrPermissionDenied, err)
	}
	return ErrPermissionDenied
}

func validPlan(p NewPlan) error {
	switch {
	case !planCodePattern.MatchString(p.Code):
		return fmt.Errorf("%w: plan code must be 2 to 32 lowercase letters, digits or _, starting with a letter", ErrInvalidArgument)
	case len(p.Name) < 1 || len(p.Name) > 60:
		return fmt.Errorf("%w: plan name must be 1 to 60 characters", ErrInvalidArgument)
	case p.Code == billing.FreePlan && p.PriceCents != 0:
		return fmt.Errorf("%w: the free plan costs nothing", ErrInvalidArgument)
	case p.Code != billing.FreePlan && (p.PriceCents < 1 || p.PriceCents > 10000000):
		return fmt.Errorf("%w: a paid plan costs 1 to 10,000,000 cents a month", ErrInvalidArgument)
	case p.MaxApps < 1 || p.MaxApps > 100000 || p.Seats < 1 || p.Seats > 100000:
		return fmt.Errorf("%w: apps and seats must be 1 to 100,000", ErrInvalidArgument)
	case p.MonthlyActivations < 0 || p.MonthlyActivations > 1000000000:
		return fmt.Errorf("%w: monthly activations must be 0 to 1,000,000,000", ErrInvalidArgument)
	case p.RetentionDays < 1 || p.RetentionDays > 3650:
		return fmt.Errorf("%w: retention must be 1 to 3650 days", ErrInvalidArgument)
	case p.ProviderPriceID != "" && (!pricePattern.MatchString(p.ProviderPriceID) || p.PriceCents == 0):
		return fmt.Errorf("%w: a Paddle price ID looks like pri_ followed by 26 letters and digits, on a paid plan only", ErrInvalidArgument)
	}
	return nil
}

func planOf(p staffstore.Plan) billing.Plan {
	return billing.Plan{
		ID: p.ID, Code: p.Code, Version: int(p.Version), Name: p.Name, PriceCents: int(p.PriceCents), MaxApps: int(p.MaxApps),
		MonthlyActivations: int(p.MonthlyActivations), Seats: int(p.Seats), RetentionDays: int(p.RetentionDays),
		ProviderPriceID: p.ProviderPriceID.String, Published: p.Status == "published", ProposedBy: p.ProposedBy.UUID,
		ApprovedBy: p.ApprovedBy.UUID, CreatedAt: p.CreatedAt.Time, PublishedAt: p.PublishedAt.Time,
	}
}
