package tenancy

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// SilenceAfter is how long a live app's devices may say nothing before the console warns.
const SilenceAfter = 24 * time.Hour

// SilentApp is an app with a live rollout whose devices stopped reporting.
type SilentApp struct {
	ID         uuid.UUID
	Name       string
	LastReport time.Time
}

// ListSilentApps returns apps with a live rollout whose devices reported
// before but not in the last 24 hours. Apps that never reported (telemetry
// off from the start) are left out, so the warning means something changed. Any member.
func (s *Service) ListSilentApps(ctx context.Context, a Actor, orgID uuid.UUID) ([]SilentApp, error) {
	var out []SilentApp
	err := s.as(ctx, a, orgID, needAppsRead, "analytics.silent_apps", func(q *tenantstore.Queries, _ member) error {
		rows, err := q.LiveAppsLastReport(ctx, orgID)
		if err != nil {
			return fmt.Errorf("live apps last report: %w", err)
		}
		for _, r := range rows {
			if r.LastReport.Valid && time.Since(r.LastReport.Time) > SilenceAfter {
				out = append(out, SilentApp{ID: r.ID, Name: r.Name, LastReport: r.LastReport.Time})
			}
		}
		return nil
	})
	return out, err
}
