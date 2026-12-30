package tenancy

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// Failed devices (insights slice 2, ADR-0017 amendment): which installations
// have trouble with an update, from raw events. Raw events are kept 90 days, so
// the window is the plan's analytics window capped at that.
const (
	rawEventDays     = 90
	maxTimelineEvent = 500
)

// problemFilter is a problem family or one problem, as update_device_status names them.
var problemFilter = regexp.MustCompile(`^(download|rollback|stuck)(\.[a-z_]{1,32})?$`)

// ProblemCount is how many installations have one problem.
type ProblemCount struct {
	Problem       string
	Installations int
}

// ProblemDevice is one installation with a problem for an update.
type ProblemDevice struct {
	InstallationID      string
	Platform, Channel   string
	RuntimeID           uuid.UUID
	Problem             string
	Tries               int
	FirstSeen, LastSeen time.Time
	// OSVersion and SDKVersion are the latest the installation reported; "" if its SDK doesn't send them.
	OSVersion, SDKVersion string
}

// DeviceEvent is one event an installation reported.
type DeviceEvent struct {
	Type              string
	UpdateID          uuid.UUID
	UpdateNumber      int
	Error             string
	Platform, Channel string
	RuntimeID         uuid.UUID
	Time              time.Time
	OSVersion         string
	SDKVersion        string
}

// ProblemFilter narrows ListProblemDevices.
type ProblemFilter struct {
	Problem string // a family (download) or one problem (download.network); "" keeps all
	Prefix  string // the start of an installation ID
}

// deviceWindow is when the plan's window, capped at the raw event window, began, and its length in days.
func deviceWindow(ctx context.Context, q *tenantstore.Queries, orgID uuid.UUID) (time.Time, int, error) {
	_, days, err := retainedSince(ctx, q, orgID)
	if err != nil {
		return time.Time{}, 0, err
	}
	days = min(days, rawEventDays)
	return time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 1-days), days, nil
}

// GetUpdateProblems counts one update's installations by problem. Any member.
func (s *Service) GetUpdateProblems(ctx context.Context, a Actor, orgID, appID, updateID uuid.UUID) ([]ProblemCount, int, error) {
	var out []ProblemCount
	var days int
	err := s.as(ctx, a, orgID, needAppsRead, "analytics.update_problems", func(q *tenantstore.Queries, _ member) error {
		if err := updateExists(ctx, q, orgID, appID, updateID); err != nil {
			return err
		}
		since, d, err := deviceWindow(ctx, q, orgID)
		if err != nil {
			return err
		}
		days = d
		rows, err := q.UpdateProblemCounts(ctx, tenantstore.UpdateProblemCountsParams{OrgID: orgID, AppID: appID,
			UpdateID: uuid.NullUUID{UUID: updateID, Valid: true}, Since: pgtype.Timestamptz{Time: since, Valid: true}})
		if err != nil {
			return fmt.Errorf("update problem counts: %w", err)
		}
		for _, r := range rows {
			out = append(out, ProblemCount{Problem: r.Problem, Installations: int(r.Installations)})
		}
		return nil
	})
	return out, days, err
}

// ListProblemDevices pages through one update's installations with a problem,
// most recently seen first, with labels for the runtimes they reported. Any member.
func (s *Service) ListProblemDevices(ctx context.Context, a Actor, orgID, appID, updateID uuid.UUID, f ProblemFilter, p paging.Request) ([]ProblemDevice, []RuntimeInfo, string, error) {
	if f.Problem != "" && !problemFilter.MatchString(f.Problem) {
		return nil, nil, "", fmt.Errorf("%w: unknown problem %q", ErrInvalidArgument, f.Problem)
	}
	if f.Prefix != "" && !installationPrefix.MatchString(f.Prefix) {
		return nil, nil, "", fmt.Errorf("%w: an installation ID has only letters, digits, _ and -", ErrInvalidArgument)
	}
	at, id, err := paging.TimeTextArgs(p.Token)
	limit, _, err := checkPage(paging.Request{Size: p.Size}, 200, err)
	if err != nil {
		return nil, nil, "", err
	}
	var out []ProblemDevice
	var runtimes []RuntimeInfo
	var next string
	err = s.as(ctx, a, orgID, needAppsRead, "analytics.problem_devices", func(q *tenantstore.Queries, _ member) error {
		if err := updateExists(ctx, q, orgID, appID, updateID); err != nil {
			return err
		}
		since, _, err := deviceWindow(ctx, q, orgID)
		if err != nil {
			return err
		}
		rows, err := q.ListProblemDevices(ctx, tenantstore.ListProblemDevicesParams{OrgID: orgID, AppID: appID,
			UpdateID: uuid.NullUUID{UUID: updateID, Valid: true}, Since: pgtype.Timestamptz{Time: since, Valid: true},
			Problem: optText(f.Problem), Prefix: optText(likeEscape(f.Prefix)), AfterTime: at, AfterID: id, MaxRows: limit + 1})
		if err != nil {
			return fmt.Errorf("list problem devices: %w", err)
		}
		rows, next = paging.Trim(rows, limit, func(r tenantstore.ListProblemDevicesRow) string {
			return paging.TimeTextToken(r.LastSeen.Time, r.InstallationID)
		})
		ids := map[uuid.UUID]bool{}
		for _, r := range rows {
			out = append(out, ProblemDevice{InstallationID: r.InstallationID, Platform: r.Platform, Channel: r.Channel, RuntimeID: r.RuntimeID,
				Problem: r.Problem, Tries: int(r.Tries), FirstSeen: r.FirstSeen.Time, LastSeen: r.LastSeen.Time,
				OSVersion: r.OsVersion, SDKVersion: r.SdkVersion})
			ids[r.RuntimeID] = true
		}
		runtimes, err = runtimeLabels(ctx, q, orgID, appID, ids)
		return err
	})
	return out, runtimes, next, err
}

// GetInstallationTimeline returns one installation's events within the window,
// newest first, at most 500; truncated says older ones were left out. Any member.
func (s *Service) GetInstallationTimeline(ctx context.Context, a Actor, orgID, appID uuid.UUID, installationID string) (events []DeviceEvent, runtimes []RuntimeInfo, truncated bool, days int, err error) {
	if !installationPattern.MatchString(installationID) {
		return nil, nil, false, 0, fmt.Errorf("%w: installation ID must be 8 to 128 letters, digits, _ or -", ErrInvalidArgument)
	}
	err = s.as(ctx, a, orgID, needAppsRead, "analytics.installation_timeline", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		since, d, err := deviceWindow(ctx, q, orgID)
		if err != nil {
			return err
		}
		days = d
		rows, err := q.InstallationTimeline(ctx, tenantstore.InstallationTimelineParams{OrgID: orgID, AppID: appID, InstallationID: installationID,
			Since: pgtype.Timestamptz{Time: since, Valid: true}, MaxRows: maxTimelineEvent + 1})
		if err != nil {
			return fmt.Errorf("installation timeline: %w", err)
		}
		if truncated = len(rows) > maxTimelineEvent; truncated {
			rows = rows[:maxTimelineEvent]
		}
		ids := map[uuid.UUID]bool{}
		for _, r := range rows {
			events = append(events, DeviceEvent{Type: r.Type, UpdateID: r.UpdateID.UUID, UpdateNumber: int(r.UpdateNumber.Int32), Error: r.Error.String,
				Platform: r.Platform, Channel: r.Channel, RuntimeID: r.RuntimeID.UUID, Time: r.OccurredAt.Time, OSVersion: r.OsVersion.String, SDKVersion: r.SdkVersion.String})
			if r.RuntimeID.Valid {
				ids[r.RuntimeID.UUID] = true
			}
		}
		runtimes, err = runtimeLabels(ctx, q, orgID, appID, ids)
		return err
	})
	return events, runtimes, truncated, days, err
}

// installationPrefix is the start of an installation ID.
var installationPrefix = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func updateExists(ctx context.Context, q *tenantstore.Queries, orgID, appID, updateID uuid.UUID) error {
	ok, err := q.UpdateExists(ctx, tenantstore.UpdateExistsParams{OrgID: orgID, AppID: appID, ID: updateID})
	if err != nil {
		return fmt.Errorf("update exists: %w", err)
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

// runtimeLabels describes the given runtimes.
func runtimeLabels(ctx context.Context, q *tenantstore.Queries, orgID, appID uuid.UUID, ids map[uuid.UUID]bool) ([]RuntimeInfo, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	list := make([]uuid.UUID, 0, len(ids))
	for id := range ids {
		list = append(list, id)
	}
	rows, err := q.RuntimeLabels(ctx, tenantstore.RuntimeLabelsParams{OrgID: orgID, AppID: appID, Ids: list})
	if err != nil {
		return nil, fmt.Errorf("runtime labels: %w", err)
	}
	out := make([]RuntimeInfo, 0, len(rows))
	for _, r := range rows {
		out = append(out, RuntimeInfo{ID: r.ID, Platform: r.Platform, FrameworkVersion: r.FrameworkVersion, Versions: r.Versions})
	}
	return out, nil
}

// likeEscape makes s match literally in a LIKE pattern ("_" is a wildcard there).
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `_`, `\_`, `%`, `\%`).Replace(s)
}
