package tenancy

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/platform/objstore"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// SetMonitorStore lets the console read stored screenshots with the
// monitoring bucket's read-only credential. Without it GetScreenshot answers ErrNotConfigured.
func (s *Service) SetMonitorStore(store *objstore.Store) { s.monitor = store }

// screenshotStates maps a stored screenshot's state to what the console shows.
var screenshotStates = map[string]string{"expected": "waiting", "uploaded": "waiting", "ready": "ready", "rejected": "rejected"}

// screenshotState is how the console names a screenshot's state; a missing or purging row is "deleted".
func screenshotState(state string) string {
	if v, ok := screenshotStates[state]; ok {
		return v
	}
	return "deleted"
}

// eventScreenshots returns the state of each kept error's screenshot by screenshot ID.
func eventScreenshots(ctx context.Context, q *tenantstore.Queries, orgID, appID uuid.UUID, events []IssueEvent) (map[uuid.UUID]string, error) {
	var ids []uuid.UUID
	for _, ev := range events {
		if ev.Error.Screenshot != nil {
			ids = append(ids, ev.ID)
		}
	}
	out := map[uuid.UUID]string{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.EventScreenshots(ctx, tenantstore.EventScreenshotsParams{OrgID: orgID, AppID: appID, ErrorIds: ids})
	if err != nil {
		return nil, fmt.Errorf("event screenshots: %w", err)
	}
	for _, r := range rows {
		out[r.ID] = r.State
	}
	return out, nil
}

// SetScreenshotCapture allows or stops masked screenshots for an app's
// devices. Owners and admins; audited.
func (s *Service) SetScreenshotCapture(ctx context.Context, a Actor, orgID, appID uuid.UUID, enabled bool) error {
	action := "monitoring.screenshots_off"
	if enabled {
		action = "monitoring.screenshots_on"
	}
	return s.as(ctx, a, orgID, needAppsManage, action, func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		if err := q.SetScreenshotCapture(ctx, tenantstore.SetScreenshotCaptureParams{OrgID: orgID, AppID: appID, CaptureScreenshot: enabled}); err != nil {
			return fmt.Errorf("set screenshot capture: %w", err)
		}
		return audit(ctx, q, m, action, "success", "app", appID)
	})
}

// GetScreenshot returns a stored screenshot's JPEG. It needs
// monitoring.sensitive and is audited.
func (s *Service) GetScreenshot(ctx context.Context, a Actor, orgID, appID, id uuid.UUID) ([]byte, error) {
	if s.monitor == nil {
		return nil, ErrNotConfigured
	}
	err := s.as(ctx, a, orgID, needMonitoringSecret, "monitoring.sensitive_read", func(q *tenantstore.Queries, m member) error {
		row, err := q.ScreenshotByID(ctx, tenantstore.ScreenshotByIDParams{OrgID: orgID, AppID: appID, ID: id})
		if err != nil {
			return notFound(err, "screenshot")
		}
		if row.State != "ready" {
			return fmt.Errorf("%w: screenshot", ErrNotFound)
		}
		return audit(ctx, q, m, "monitoring.sensitive_read", "success", "app", appID)
	})
	if err != nil {
		return nil, err
	}
	img, err := s.monitor.ReadMonitor(ctx, monitor.AttachmentKey(orgID, appID, id), monitor.MaxAttachmentBody)
	if errors.Is(err, objstore.ErrNotFound) {
		return nil, fmt.Errorf("%w: screenshot", ErrNotFound)
	}
	return img, err
}

// PurgeScreenshots marks all of an app's screenshots for deletion and
// returns how many; the worker deletes them within a minute. Owners and admins; audited.
func (s *Service) PurgeScreenshots(ctx context.Context, a Actor, orgID, appID uuid.UUID) (int64, error) {
	var n int64
	err := s.as(ctx, a, orgID, needAppsManage, "monitoring.screenshots_purged", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		var err error
		if n, err = q.PurgeScreenshots(ctx, tenantstore.PurgeScreenshotsParams{OrgID: orgID, AppID: appID}); err != nil {
			return fmt.Errorf("purge screenshots: %w", err)
		}
		return audit(ctx, q, m, "monitoring.screenshots_purged", "success", "app", appID)
	})
	return n, err
}
