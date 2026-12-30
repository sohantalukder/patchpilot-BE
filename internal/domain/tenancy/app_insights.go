package tenancy

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// RuntimeInfo labels a runtime devices reported: its platform, React Native
// version and the store versions built on it, newest first.
type RuntimeInfo struct {
	ID               uuid.UUID
	Platform         string
	FrameworkVersion string
	Versions         []string
}

// RuntimePoint is one day's installations on one runtime.
type RuntimePoint struct {
	Day       time.Time
	RuntimeID uuid.UUID
	Installs  int
}

// ReachPoint is one day's 7- and 28-day active installations and new ones.
type ReachPoint struct {
	Day                          time.Time
	Active7d, Active28d, NewInst int
}

// HourPoint is one UTC hour's app starts.
type HourPoint struct {
	Day            time.Time
	Hour, Sessions int
}

// DimensionPoint is one day's installations with one OS version, SDK version
// or channel ("" when the device did not say).
type DimensionPoint struct {
	Day                        time.Time
	Platform, Dimension, Value string
	Installs                   int
}

// ErrorPoint is one day's installations that reported one failed-download or rollback reason.
type ErrorPoint struct {
	Day                   time.Time
	Platform, Kind, Error string
	Installs              int
}

// hoursWindow is how far back the start-time heatmap looks.
const hoursWindow = 28

// AppInsights is an app's delivery (every update's funnel added up per day
// and platform) and runtime use over a period clipped to the plan's window.
type AppInsights struct {
	Delivery      []FunnelPoint
	Runtimes      []RuntimeInfo
	RuntimePoints []RuntimePoint
	Reach         []ReachPoint
	Hours         []HourPoint
	Dimensions    []DimensionPoint
	Errors        []ErrorPoint
	ComputedAt    time.Time
	RetainedDays  int
}

// GetAppInsights returns an app's delivery and runtime use for the last days days (1 to 730), today included.
func (s *Service) GetAppInsights(ctx context.Context, a Actor, orgID, appID uuid.UUID, days int) (AppInsights, error) {
	since, err := periodStart(days)
	if err != nil {
		return AppInsights{}, err
	}
	var out AppInsights
	err = s.as(ctx, a, orgID, needAppsRead, "analytics.insights", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		kept, retained, err := retainedSince(ctx, q, orgID)
		if err != nil {
			return err
		}
		out.RetainedDays = retained
		if kept.After(since) {
			since = kept
		}
		from := pgtype.Date{Time: since, Valid: true}
		delivery, err := q.AppDelivery(ctx, tenantstore.AppDeliveryParams{OrgID: orgID, AppID: appID, Since: from})
		if err != nil {
			return fmt.Errorf("app delivery: %w", err)
		}
		for _, r := range delivery {
			out.Delivery = append(out.Delivery, FunnelPoint{Day: r.Day.Time, Platform: r.Platform, Downloaded: int(r.Downloaded),
				DownloadFailed: int(r.DownloadFailed), Started: int(r.Started), Healthy: int(r.Healthy), RolledBack: int(r.RolledBack)})
		}
		points, err := q.AppRuntimeUsage(ctx, tenantstore.AppRuntimeUsageParams{OrgID: orgID, AppID: appID, Since: from})
		if err != nil {
			return fmt.Errorf("app runtime usage: %w", err)
		}
		for _, r := range points {
			out.RuntimePoints = append(out.RuntimePoints, RuntimePoint{Day: r.Day.Time, RuntimeID: r.RuntimeID, Installs: int(r.Installs)})
		}
		labels, err := q.AppRuntimeLabels(ctx, tenantstore.AppRuntimeLabelsParams{OrgID: orgID, AppID: appID, Since: from})
		if err != nil {
			return fmt.Errorf("app runtime labels: %w", err)
		}
		for _, r := range labels {
			out.Runtimes = append(out.Runtimes, RuntimeInfo{ID: r.ID, Platform: r.Platform, FrameworkVersion: r.FrameworkVersion, Versions: r.Versions})
		}
		reach, err := q.AppReach(ctx, tenantstore.AppReachParams{OrgID: orgID, AppID: appID, Since: from})
		if err != nil {
			return fmt.Errorf("app reach: %w", err)
		}
		for _, r := range reach {
			out.Reach = append(out.Reach, ReachPoint{Day: r.Day.Time, Active7d: int(r.Active7d), Active28d: int(r.Active28d), NewInst: int(r.NewInstalls)})
		}
		dims, err := q.AppDimensions(ctx, tenantstore.AppDimensionsParams{OrgID: orgID, AppID: appID, Since: from})
		if err != nil {
			return fmt.Errorf("app dimensions: %w", err)
		}
		for _, r := range dims {
			out.Dimensions = append(out.Dimensions, DimensionPoint{Day: r.Day.Time, Platform: r.Platform, Dimension: r.Dimension, Value: r.Value, Installs: int(r.Installs)})
		}
		errs, err := q.AppErrors(ctx, tenantstore.AppErrorsParams{OrgID: orgID, AppID: appID, Since: from})
		if err != nil {
			return fmt.Errorf("app errors: %w", err)
		}
		for _, r := range errs {
			out.Errors = append(out.Errors, ErrorPoint{Day: r.Day.Time, Platform: r.Platform, Kind: r.Kind, Error: r.Error, Installs: int(r.Installs)})
		}
		hoursFrom, _ := periodStart(hoursWindow)
		if kept.After(hoursFrom) {
			hoursFrom = kept
		}
		hours, err := q.AppHours(ctx, tenantstore.AppHoursParams{OrgID: orgID, AppID: appID, Since: pgtype.Date{Time: hoursFrom, Valid: true}})
		if err != nil {
			return fmt.Errorf("app hours: %w", err)
		}
		for _, r := range hours {
			out.Hours = append(out.Hours, HourPoint{Day: r.Day.Time, Hour: int(r.Hour), Sessions: int(r.Sessions)})
		}
		out.ComputedAt, err = computedAt(ctx, q, orgID, appID)
		return err
	})
	return out, err
}
