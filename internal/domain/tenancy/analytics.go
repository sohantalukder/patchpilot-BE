package tenancy

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// Release health limits (ADR-0017 §6–§8).
const (
	// MaxUsageDays is the longest period one read asks for: a year and the
	// year before it, for comparison. The plan's window clips it.
	MaxUsageDays = 730
	// MinHealthSample is how many installations must have started an update before a rate means anything.
	MinHealthSample = 500
	// MinGuardrailStarts is the smallest sample a guardrail may act on.
	MinGuardrailStarts = 100
)

// Deleting an installation's data is for owners and admins, never tokens.
var needTelemetryDelete = need{perm: authz.AppsManage}

var installationPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8,128}$`)

// UsagePoint is one day's installations on one platform and update (uuid.Nil: the embedded bundle).
type UsagePoint struct {
	Day      time.Time
	Platform string
	UpdateID uuid.UUID
	Installs int
}

// FunnelPoint is one day's distinct installations per stage for one update and platform.
type FunnelPoint struct {
	Day                                                      time.Time
	Platform                                                 string
	Downloaded, DownloadFailed, Started, Healthy, RolledBack int
}

// AppUsage is an app's daily installations. ComputedAt is zero before the
// first rollup. RetainedDays is the plan's analytics window (ADR-0019 §4);
// days before it are left out.
type AppUsage struct {
	Points       []UsagePoint
	ComputedAt   time.Time
	RetainedDays int
}

// UpdateHealth is one update's daily funnel within the plan's analytics window.
type UpdateHealth struct {
	Points       []FunnelPoint
	ComputedAt   time.Time
	RetainedDays int
}

// periodStart is the first UTC day of the last days days, today included.
func periodStart(days int) (time.Time, error) {
	if days < 1 || days > MaxUsageDays {
		return time.Time{}, fmt.Errorf("%w: days must be 1 to %d", ErrInvalidArgument, MaxUsageDays)
	}
	return time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 1-days), nil
}

// retainedSince is the first UTC day the organization's plan shows, and the plan's window in days.
func retainedSince(ctx context.Context, q *tenantstore.Queries, orgID uuid.UUID) (time.Time, int, error) {
	plan, _, err := entitlement(ctx, q, orgID, time.Now())
	if err != nil {
		return time.Time{}, 0, err
	}
	return time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 1-plan.RetentionDays), plan.RetentionDays, nil
}

// GetAppUsage returns an app's daily installations for the last days days (1 to 730), today included.
func (s *Service) GetAppUsage(ctx context.Context, a Actor, orgID, appID uuid.UUID, days int) (AppUsage, error) {
	since, err := periodStart(days)
	if err != nil {
		return AppUsage{}, err
	}
	var out AppUsage
	err = s.as(ctx, a, orgID, needAppsRead, "analytics.usage", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		kept, days, err := retainedSince(ctx, q, orgID)
		if err != nil {
			return err
		}
		out.RetainedDays = days
		if kept.After(since) {
			since = kept
		}
		rows, err := q.AppUsage(ctx, tenantstore.AppUsageParams{OrgID: orgID, AppID: appID, Since: pgtype.Date{Time: since, Valid: true}})
		if err != nil {
			return fmt.Errorf("app usage: %w", err)
		}
		for _, r := range rows {
			out.Points = append(out.Points, UsagePoint{Day: r.Day.Time, Platform: r.Platform, UpdateID: r.UpdateID.UUID, Installs: int(r.Installs)})
		}
		out.ComputedAt, err = computedAt(ctx, q, orgID, appID)
		return err
	})
	return out, err
}

// GetUpdateHealth returns one update's daily funnel over the retained period.
func (s *Service) GetUpdateHealth(ctx context.Context, a Actor, orgID, appID, updateID uuid.UUID) (UpdateHealth, error) {
	var out UpdateHealth
	err := s.as(ctx, a, orgID, needAppsRead, "analytics.update_health", func(q *tenantstore.Queries, _ member) error {
		ok, err := q.UpdateExists(ctx, tenantstore.UpdateExistsParams{OrgID: orgID, AppID: appID, ID: updateID})
		if err != nil {
			return fmt.Errorf("update exists: %w", err)
		}
		if !ok {
			return ErrNotFound
		}
		kept, days, err := retainedSince(ctx, q, orgID)
		if err != nil {
			return err
		}
		out.RetainedDays = days
		rows, err := q.UpdateFunnel(ctx, tenantstore.UpdateFunnelParams{OrgID: orgID, AppID: appID, UpdateID: updateID})
		if err != nil {
			return fmt.Errorf("update funnel: %w", err)
		}
		for _, r := range rows {
			if r.Day.Time.Before(kept) {
				continue
			}
			out.Points = append(out.Points, FunnelPoint{Day: r.Day.Time, Platform: r.Platform, Downloaded: int(r.Downloaded),
				DownloadFailed: int(r.DownloadFailed), Started: int(r.Started), Healthy: int(r.Healthy), RolledBack: int(r.RolledBack)})
		}
		out.ComputedAt, err = computedAt(ctx, q, orgID, appID)
		return err
	})
	return out, err
}

func computedAt(ctx context.Context, q *tenantstore.Queries, orgID, appID uuid.UUID) (time.Time, error) {
	t, err := q.AppComputedAt(ctx, tenantstore.AppComputedAtParams{OrgID: orgID, AppID: appID})
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("computed at: %w", err)
	}
	return t.Time, nil
}

// Guardrail pauses a deployment when its update's rollback rate goes above
// MaxRollbackBP (basis points) once MinStarts installations started it. A
// zero MaxRollbackBP turns it off.
type Guardrail struct {
	MaxRollbackBP int
	MinStarts     int
}

// SetDeploymentGuardrail sets or clears a deployment's guardrail. It never
// changes the deployment's state; the worker pauses it when the guardrail trips.
func (s *Service) SetDeploymentGuardrail(ctx context.Context, a Actor, orgID, appID, deploymentID uuid.UUID, g Guardrail) (Deployment, error) {
	if g.MaxRollbackBP < 0 || g.MaxRollbackBP > 10000 {
		return Deployment{}, fmt.Errorf("%w: the maximum rollback rate must be 0 (off) to 10000 basis points", ErrInvalidArgument)
	}
	if g.MinStarts == 0 {
		g.MinStarts = MinHealthSample
	}
	if g.MinStarts < MinGuardrailStarts || g.MinStarts > 1000000 {
		return Deployment{}, fmt.Errorf("%w: the minimum sample must be %d to 1000000 started installations", ErrInvalidArgument, MinGuardrailStarts)
	}
	var out Deployment
	err := s.as(ctx, a, orgID, needDeploymentsManage, "deployment.guardrail", func(q *tenantstore.Queries, m member) error {
		cur, err := loadDeployment(ctx, q, orgID, appID, deploymentID)
		if err != nil {
			return err
		}
		if cur.Track == "data" {
			return fmt.Errorf("%w: guardrails watch update rollbacks; data deployments send no device events", ErrInvalidArgument)
		}
		p := tenantstore.SetDeploymentGuardrailParams{OrgID: orgID, AppID: appID, ID: deploymentID, MinStarts: int32(g.MinStarts)}
		if g.MaxRollbackBP > 0 {
			p.MaxRollbackBp = pgtype.Int4{Int32: int32(g.MaxRollbackBP), Valid: true}
		}
		n, err := q.SetDeploymentGuardrail(ctx, p)
		if err != nil {
			return fmt.Errorf("set guardrail: %w", err)
		}
		if n != 1 {
			return ErrNotFound
		}
		if err := audit(ctx, q, m, "deployment.guardrail", "success", "deployment", deploymentID); err != nil {
			return err
		}
		out, err = loadDeployment(ctx, q, orgID, appID, deploymentID)
		return err
	})
	return out, err
}

// DeleteInstallationData deletes one installation's raw events and has the
// worker recompute the days they were in. Rollups older than raw retention
// keep their counts; they hold no installation IDs.
func (s *Service) DeleteInstallationData(ctx context.Context, a Actor, orgID, appID uuid.UUID, installationID string) (int64, error) {
	if !installationPattern.MatchString(installationID) {
		return 0, fmt.Errorf("%w: not an installation ID", ErrInvalidArgument)
	}
	var n int64
	err := s.as(ctx, a, orgID, needTelemetryDelete, "telemetry.delete_installation", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		var err error
		n, err = q.DeleteInstallationEvents(ctx, tenantstore.DeleteInstallationEventsParams{OrgID: orgID, AppID: appID, InstallationID: installationID})
		if err != nil {
			return fmt.Errorf("delete installation events: %w", err)
		}
		if err := q.DeleteInstallationHash(ctx, tenantstore.DeleteInstallationHashParams{OrgID: orgID, AppID: appID, InstallationID: installationID}); err != nil {
			return fmt.Errorf("delete installation hash: %w", err)
		}
		return audit(ctx, q, m, "telemetry.delete_installation", "success", "app", appID)
	})
	return n, err
}
