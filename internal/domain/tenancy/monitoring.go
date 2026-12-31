package tenancy

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// MonitoringSetup is what the Setup screen's checklist needs for one app
// (ADR-0036, P14 A1). A zero time means the step hasn't happened.
type MonitoringSetup struct {
	// Monitoring is "on", "paused" or "off"; an app never turned on is paused.
	Monitoring     string
	UpdatedAt      time.Time
	SDKSeenAt      time.Time
	FirstRecordDay time.Time
	TestErrorAt    time.Time
}

var needMonitoringRead = need{perm: authz.MonitoringRead}

// GetMonitoringSetup returns an app's monitoring state and setup progress.
func (s *Service) GetMonitoringSetup(ctx context.Context, a Actor, orgID, appID uuid.UUID) (MonitoringSetup, error) {
	out := MonitoringSetup{Monitoring: "paused"}
	err := s.as(ctx, a, orgID, needMonitoringRead, "monitoring.setup.get", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		row, err := q.MonitoringSetup(ctx, tenantstore.MonitoringSetupParams{OrgID: orgID, AppID: appID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("monitoring setup: %w", err)
		}
		out = MonitoringSetup{Monitoring: row.Monitoring, UpdatedAt: row.UpdatedAt.Time, SDKSeenAt: row.SdkSeenAt.Time,
			FirstRecordDay: row.FirstRecordDay.Time, TestErrorAt: row.TestErrorAt.Time}
		return nil
	})
	return out, err
}

// SetMonitoring turns an app's monitoring on, pauses it (devices keep what
// they hold) or turns it off (devices delete it). Owners and admins; audited.
func (s *Service) SetMonitoring(ctx context.Context, a Actor, orgID, appID uuid.UUID, monitoring string) error {
	if monitoring != "on" && monitoring != "paused" && monitoring != "off" {
		return fmt.Errorf("%w: monitoring must be on, paused or off", ErrInvalidArgument)
	}
	return s.as(ctx, a, orgID, needAppsManage, "monitoring.set", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		if err := q.SetMonitoring(ctx, tenantstore.SetMonitoringParams{OrgID: orgID, AppID: appID, Monitoring: monitoring}); err != nil {
			return fmt.Errorf("set monitoring: %w", err)
		}
		return audit(ctx, q, m, "monitoring.set_"+monitoring, "success", "app", appID)
	})
}
