package tenancy

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/domain/billing"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// Entitlement checks (ADR-0019 §4). Each runs inside the caller's
// authorized transaction, so the check and the change commit together.

// entitlement is the organization's effective plan now and its subscription, if any.
func entitlement(ctx context.Context, q *tenantstore.Queries, orgID uuid.UUID, now time.Time) (billing.Plan, *billing.Subscription, error) {
	free, err := q.CurrentPlan(ctx, billing.FreePlan)
	if err != nil {
		return billing.Plan{}, nil, fmt.Errorf("free plan: %w", err)
	}
	row, err := q.GetSubscription(ctx, orgID)
	if errors.Is(err, pgx.ErrNoRows) {
		return planOf(free), nil, nil
	}
	if err != nil {
		return billing.Plan{}, nil, fmt.Errorf("get subscription: %w", err)
	}
	sub := subscriptionOf(row)
	return billing.Effective(&sub, planOf(free), now), &sub, nil
}

// quota is this month's healthy activations against plan's limit.
func quota(ctx context.Context, q *tenantstore.Queries, orgID uuid.UUID, plan billing.Plan, now time.Time) (billing.Quota, error) {
	month := billing.MonthOf(now)
	out := billing.Quota{Month: month, Limit: plan.MonthlyActivations}
	m := pgtype.Date{Time: month, Valid: true}
	used, err := q.MonthActivations(ctx, tenantstore.MonthActivationsParams{OrgID: orgID, Month: m})
	if err != nil {
		return out, fmt.Errorf("month activations: %w", err)
	}
	out.Used = used
	if used <= int64(plan.MonthlyActivations) {
		return out, nil
	}
	at, err := q.QuotaPassedAt(ctx, tenantstore.QuotaPassedAtParams{OrgID: orgID, Month: m, ActivationLimit: int64(plan.MonthlyActivations)})
	if err != nil {
		return out, fmt.Errorf("quota passed at: %w", err)
	}
	out.OverSince = at.Time
	return out, nil
}

// allowApp refuses a new app once the plan's app limit is reached.
func allowApp(ctx context.Context, q *tenantstore.Queries, orgID uuid.UUID) error {
	if err := q.LockOrgEntitlements(ctx, orgID); err != nil {
		return fmt.Errorf("lock entitlements: %w", err)
	}
	plan, _, err := entitlement(ctx, q, orgID, time.Now())
	if err != nil {
		return err
	}
	n, err := q.CountApps(ctx, orgID)
	if err != nil {
		return fmt.Errorf("count apps: %w", err)
	}
	if n >= int64(plan.MaxApps) {
		return fmt.Errorf("%w: the %s plan includes %s; choose a bigger plan to add more", ErrQuotaExceeded, plan.Name, count(plan.MaxApps, "app", "apps"))
	}
	return nil
}

// allowSeat refuses giving role to one more person once members and pending
// invitations fill the plan's seats. Approvers don't take a seat. adding is
// false when that person is already counted (accepting their own invitation).
func allowSeat(ctx context.Context, q *tenantstore.Queries, orgID uuid.UUID, role authz.Role, adding bool) error {
	if role == authz.Approver {
		return nil
	}
	if err := q.LockOrgEntitlements(ctx, orgID); err != nil {
		return fmt.Errorf("lock entitlements: %w", err)
	}
	plan, _, err := entitlement(ctx, q, orgID, time.Now())
	if err != nil {
		return err
	}
	n, err := q.CountSeats(ctx, orgID)
	if err != nil {
		return fmt.Errorf("count seats: %w", err)
	}
	if adding {
		n++
	}
	if int(n) > plan.Seats {
		return fmt.Errorf("%w: the %s plan includes %s, and approvers don't take one; choose a bigger plan to add people", ErrQuotaExceeded, plan.Name, count(plan.Seats, "seat", "seats"))
	}
	return nil
}

// allowDeployment refuses a new deployment once the month's activations
// passed the limit and the grace ended, unless the update was already
// published on this target (a rollback). Steps of existing deployments,
// pause, resume and withdraw never come here.
func allowDeployment(ctx context.Context, q *tenantstore.Queries, tk targetKey, updateID uuid.UUID) error {
	now := time.Now()
	plan, _, err := entitlement(ctx, q, tk.org, now)
	if err != nil {
		return err
	}
	qu, err := quota(ctx, q, tk.org, plan, now)
	if err != nil {
		return err
	}
	if !qu.Restricted(now) {
		return nil
	}
	rollback, err := q.PublishedOnTarget(ctx, tenantstore.PublishedOnTargetParams{
		OrgID: tk.org, AppID: tk.app, Platform: tk.platform, RuntimeID: tk.runtime, ChannelID: tk.channel, UpdateID: uuid.NullUUID{UUID: updateID, Valid: true},
	})
	if err != nil {
		return fmt.Errorf("published on target: %w", err)
	}
	if rollback {
		return nil
	}
	return fmt.Errorf("%w: this month's %d healthy activations passed the %s plan's %d and the 7-day grace ended; new updates wait for next month or a bigger plan (rollbacks, withdraws and existing deployments still work)",
		ErrQuotaExceeded, qu.Used, plan.Name, plan.MonthlyActivations)
}

func planOf(p tenantstore.Plan) billing.Plan {
	return billing.Plan{
		ID: p.ID, Code: p.Code, Version: int(p.Version), Name: p.Name, PriceCents: int(p.PriceCents), MaxApps: int(p.MaxApps),
		MonthlyActivations: int(p.MonthlyActivations), Seats: int(p.Seats), RetentionDays: int(p.RetentionDays),
		ProviderPriceID: p.ProviderPriceID.String, Published: p.Status == "published", ProposedBy: p.ProposedBy.UUID,
		ApprovedBy: p.ApprovedBy.UUID, CreatedAt: p.CreatedAt.Time, PublishedAt: p.PublishedAt.Time,
	}
}

func subscriptionOf(r tenantstore.GetSubscriptionRow) billing.Subscription {
	s := r.Subscription
	return billing.Subscription{
		Plan: planOf(r.Plan), Status: s.Status, ProviderSubscriptionID: s.ProviderSubscriptionID, ProviderCustomerID: s.ProviderCustomerID,
		PeriodStart: s.PeriodStart.Time, PeriodEnd: s.PeriodEnd.Time, PastDueSince: s.PastDueSince.Time, CancelAt: s.CancelAt.Time,
	}
}

func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
