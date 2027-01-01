package tenancy

import (
	"context"
	"fmt"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// Release stages (ADR-0049 §5).
const (
	StageAdopted  = "adopted"
	StageLow      = "low_adoption"
	StageReplaced = "replaced"

	adoptedShare      = 0.10
	defaultHealthDays = 14
)

// HealthFilter narrows release health: a period of 1 to 90 days (0 means 14),
// a platform ("", android or ios) and a channel ("" for every channel).
type HealthFilter struct {
	Days     int
	Platform string
	Channel  string
}

// ReleaseHealth is one release's health over the period, with its adoption over the last 24 hours.
type ReleaseHealth struct {
	Version              string
	Platforms            []string
	Sessions             int64
	Errored              int64
	Abnormal             int64
	Crashed              int64
	Installations        int64
	CrashedInstallations int64
	// Adoption is the release's share of the last 24 hours' sessions, 0 to 1.
	Adoption       float64
	RecentSessions int64
	Stage          string
	NewIssues      int64
	FirstAt        time.Time
	LastAt         time.Time
}

// ReleaseDay is one UTC day of a release.
type ReleaseDay struct {
	Day                                  time.Time
	Sessions, Errored, Abnormal, Crashed int64
}

// ReleaseUpdate is a release's sessions under one OTA update; a nil UpdateID is the store build.
type ReleaseUpdate struct {
	UpdateID     uuid.UUID
	UpdateNumber int
	Sessions     int64
	Crashed      int64
}

// ReleaseIssue is an issue that first appeared in a release.
type ReleaseIssue struct {
	Number  int
	Type    string
	Culprit string
	Events  int64
}

// ReleaseDetail is a release's health with its days, OTA updates, new issues and session lengths.
type ReleaseDetail struct {
	ReleaseHealth
	Days    []ReleaseDay
	Updates []ReleaseUpdate
	Issues  []ReleaseIssue
	// DurationP50 and DurationP90 are estimated session lengths in ms; HasDuration is false without ended sessions.
	DurationP50, DurationP90 float64
	HasDuration              bool
}

// checkHealthFilter refuses a filter the counters can't answer and returns the period's first UTC day.
func checkHealthFilter(f *HealthFilter, now time.Time) (pgtype.Date, error) {
	if f.Days == 0 {
		f.Days = defaultHealthDays
	}
	switch {
	case f.Days < 1 || f.Days > 90:
		return pgtype.Date{}, fmt.Errorf("%w: the period is 1 to 90 days", ErrInvalidArgument)
	case f.Platform != "" && !slices.Contains(platforms, f.Platform):
		return pgtype.Date{}, fmt.Errorf("%w: the platform is android or ios", ErrInvalidArgument)
	case !utf8.ValidString(f.Channel) || utf8.RuneCountInString(f.Channel) > 100:
		return pgtype.Date{}, fmt.Errorf("%w: a channel is at most 100 characters", ErrInvalidArgument)
	}
	return pgtype.Date{Time: now.UTC().Truncate(24*time.Hour).AddDate(0, 0, 1-f.Days), Valid: true}, nil
}

// withStages fills adoption and stage. rows come newest version first, so a
// release is replaced when one before it in the list is adopted.
func withStages(rows []tenantstore.ListReleaseHealthRow) []ReleaseHealth {
	out := make([]ReleaseHealth, 0, len(rows))
	newerAdopted := false
	for _, r := range rows {
		h := ReleaseHealth{Version: r.AppVersion, Platforms: r.Platforms, Sessions: r.Sessions, Errored: r.Errored, Abnormal: r.Abnormal, Crashed: r.Crashed,
			Installations: r.Installations, CrashedInstallations: r.CrashedInstallations, RecentSessions: r.RecentSessions, NewIssues: r.NewIssues,
			FirstAt: r.FirstAt.Time, LastAt: r.LastAt.Time}
		if r.RecentTotal > 0 {
			h.Adoption = float64(r.RecentSessions) / float64(r.RecentTotal)
		}
		switch {
		case h.Adoption >= adoptedShare:
			h.Stage = StageAdopted
		case newerAdopted:
			h.Stage = StageReplaced
		default:
			h.Stage = StageLow
		}
		newerAdopted = newerAdopted || h.Stage == StageAdopted
		out = append(out, h)
	}
	return out
}

func (s *Service) releaseList(ctx context.Context, q *tenantstore.Queries, orgID, appID uuid.UUID, since pgtype.Date, f HealthFilter) ([]ReleaseHealth, error) {
	rows, err := q.ListReleaseHealth(ctx, tenantstore.ListReleaseHealthParams{OrgID: orgID, AppID: appID, Since: since, Platform: f.Platform, Channel: f.Channel})
	if err != nil {
		return nil, fmt.Errorf("release health: %w", err)
	}
	return withStages(rows), nil
}

// ListReleaseHealth returns the app's releases with sessions in the period, newest version first (ADR-0049).
func (s *Service) ListReleaseHealth(ctx context.Context, a Actor, orgID, appID uuid.UUID, f HealthFilter) ([]ReleaseHealth, error) {
	since, err := checkHealthFilter(&f, time.Now())
	if err != nil {
		return nil, err
	}
	var out []ReleaseHealth
	err = s.as(ctx, a, orgID, needMonitoringRead, "release_health.list", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		out, err = s.releaseList(ctx, q, orgID, appID, since, f)
		return err
	})
	return out, err
}

// GetReleaseHealth returns one release's health in the period with its days, OTA updates, new issues and session lengths.
func (s *Service) GetReleaseHealth(ctx context.Context, a Actor, orgID, appID uuid.UUID, version string, f HealthFilter) (ReleaseDetail, error) {
	since, err := checkHealthFilter(&f, time.Now())
	if err != nil {
		return ReleaseDetail{}, err
	}
	var out ReleaseDetail
	err = s.as(ctx, a, orgID, needMonitoringRead, "release_health.get", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		list, err := s.releaseList(ctx, q, orgID, appID, since, f)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(list, func(h ReleaseHealth) bool { return h.Version == version })
		if i < 0 {
			return fmt.Errorf("%w: no sessions of this release in the period", ErrNotFound)
		}
		out.ReleaseHealth = list[i]
		o, ap, v, sn, pl, ch := orgID, appID, version, since, f.Platform, f.Channel
		days, err := q.ReleaseHealthDays(ctx, tenantstore.ReleaseHealthDaysParams{OrgID: o, AppID: ap, Version: v, Since: sn, Platform: pl, Channel: ch})
		if err != nil {
			return fmt.Errorf("release days: %w", err)
		}
		for _, d := range days {
			out.Days = append(out.Days, ReleaseDay{Day: d.Day.Time, Sessions: d.Sessions, Errored: d.Errored, Abnormal: d.Abnormal, Crashed: d.Crashed})
		}
		durations, err := q.ReleaseHealthDurations(ctx, tenantstore.ReleaseHealthDurationsParams{OrgID: o, AppID: ap, Version: v, Since: sn, Platform: pl, Channel: ch})
		if err != nil {
			return fmt.Errorf("release durations: %w", err)
		}
		counts := make([]int64, len(monitor.DurationBounds)+1)
		for _, row := range durations {
			for j, c := range row {
				if j < len(counts) {
					counts[j] += int64(c)
				}
			}
		}
		out.DurationP50, out.HasDuration = monitor.DurationPercentile(counts, 0.5)
		out.DurationP90, _ = monitor.DurationPercentile(counts, 0.9)
		updates, err := q.ReleaseHealthUpdates(ctx, tenantstore.ReleaseHealthUpdatesParams{OrgID: o, AppID: ap, Version: v, Since: sn, Platform: pl, Channel: ch})
		if err != nil {
			return fmt.Errorf("release updates: %w", err)
		}
		for _, u := range updates {
			out.Updates = append(out.Updates, ReleaseUpdate{UpdateID: u.UpdateID, UpdateNumber: int(u.UpdateNumber), Sessions: u.Sessions, Crashed: u.Crashed})
		}
		issues, err := q.ReleaseNewIssues(ctx, tenantstore.ReleaseNewIssuesParams{OrgID: orgID, AppID: appID, Version: version})
		if err != nil {
			return fmt.Errorf("release issues: %w", err)
		}
		for _, r := range issues {
			out.Issues = append(out.Issues, ReleaseIssue{Number: int(r.Number), Type: r.Type, Culprit: r.Culprit, Events: r.Events})
		}
		return nil
	})
	return out, err
}
