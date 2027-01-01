package tenancy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// SetProfileSampleRate sets the share of sampled traces devices profile, 0 to 1 (ADR-0058 §1). Owners and admins;
// audited.
func (s *Service) SetProfileSampleRate(ctx context.Context, a Actor, orgID, appID uuid.UUID, rate float64) error {
	if math.IsNaN(rate) || rate < 0 || rate > 1 {
		return fmt.Errorf("%w: a profile sample rate is 0 to 1", ErrInvalidArgument)
	}
	return s.as(ctx, a, orgID, needAppsManage, "monitoring.profile_rate", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		if err := q.SetProfileSampleRate(ctx, tenantstore.SetProfileSampleRateParams{OrgID: orgID, AppID: appID, ProfileSampleRate: float32(rate)}); err != nil {
			return fmt.Errorf("set profile sample rate: %w", err)
		}
		return audit(ctx, q, m, "monitoring.profile_rate", "success", "app", appID)
	})
}

// ProfileInfo is one profile as lists show it.
type ProfileInfo struct {
	ID                                      uuid.UUID
	At                                      time.Time
	Platform, AppVersion, AppBuild, TraceID string
	Screen                                  string
	DurationMs                              int
}

// ProfileSummary is an app's profiles over a period: the newest 50 and the functions with the most self time.
type ProfileSummary struct {
	Profiles  []ProfileInfo
	Functions []monitor.FunctionTime
	TotalMs   int
}

// GetProfiles returns an app's newest profiles over the last 1 to 30 days, of one screen or all, and the 25 functions
// with the most self time across the newest 200.
func (s *Service) GetProfiles(ctx context.Context, a Actor, orgID, appID uuid.UUID, screen string, days int) (ProfileSummary, error) {
	if days < 1 || days > 30 || len(screen) > 128 {
		return ProfileSummary{}, fmt.Errorf("%w: 1 to 30 days and a screen of at most 128 bytes", ErrInvalidArgument)
	}
	since := pgtype.Timestamptz{Time: time.Now().AddDate(0, 0, -days), Valid: true}
	var out ProfileSummary
	err := s.as(ctx, a, orgID, needMonitoringRead, "monitoring.profiles", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.ListProfiles(ctx, tenantstore.ListProfilesParams{OrgID: orgID, AppID: appID, Since: since, Screen: screen})
		if err != nil {
			return fmt.Errorf("profiles: %w", err)
		}
		for _, r := range rows {
			out.Profiles = append(out.Profiles, ProfileInfo{ID: r.ID, At: r.OccurredAt.Time, Platform: r.Platform, AppVersion: r.AppVersion,
				AppBuild: r.AppBuild, TraceID: r.TraceID, Screen: r.Screen, DurationMs: int(r.DurationMs)})
		}
		bodies, err := q.ProfileBodies(ctx, tenantstore.ProfileBodiesParams{OrgID: orgID, AppID: appID, Since: since, Screen: screen})
		if err != nil {
			return fmt.Errorf("profile bodies: %w", err)
		}
		profiles := make([]monitor.Profile, 0, len(bodies))
		for _, b := range bodies {
			var p monitor.Profile
			if err := json.Unmarshal(b, &p); err != nil {
				return fmt.Errorf("profile: %w", err)
			}
			profiles = append(profiles, p)
		}
		out.Functions, out.TotalMs = monitor.SelfTimes(profiles, 25)
		return nil
	})
	return out, err
}

// GetProfile returns one profile with its frames and samples.
func (s *Service) GetProfile(ctx context.Context, a Actor, orgID, appID, id uuid.UUID) (ProfileInfo, monitor.Profile, error) {
	var info ProfileInfo
	var p monitor.Profile
	err := s.as(ctx, a, orgID, needMonitoringRead, "monitoring.profile", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		r, err := q.ProfileByID(ctx, tenantstore.ProfileByIDParams{OrgID: orgID, AppID: appID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: profile", ErrNotFound)
		}
		if err != nil {
			return fmt.Errorf("profile: %w", err)
		}
		info = ProfileInfo{ID: r.ID, At: r.OccurredAt.Time, Platform: r.Platform, AppVersion: r.AppVersion, AppBuild: r.AppBuild,
			TraceID: r.TraceID, Screen: r.Screen, DurationMs: int(r.DurationMs)}
		return json.Unmarshal(r.Profile, &p)
	})
	return info, p, err
}
