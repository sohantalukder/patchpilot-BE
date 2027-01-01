package tenancy

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// VitalsFilter narrows the Performance tab (ADR-0050 §5): 1 to 30 days (0 means 7), one release or "", one platform or "".
type VitalsFilter struct {
	Days     int
	Version  string
	Platform string
}

// VitalStart is app start times for one kind ("app.start.cold" or "app.start.warm"), overall (Version "") or for one release.
type VitalStart struct {
	Op, Version   string
	Count         int64
	P50, P75, P95 float64
}

// VitalScreen is one screen's loads and frames.
type VitalScreen struct {
	Screen               string
	Loads                int64
	P50, P95             float64
	Frames, Slow, Frozen int64
}

// VitalCall is one HTTP call's timing and failures, by host and description.
type VitalCall struct {
	Host, Description string
	Calls, Failed     int64
	P50, P95          float64
}

// Vitals is what the Performance tab shows.
type Vitals struct {
	Starts  []VitalStart
	Screens []VitalScreen
	Calls   []VitalCall
}

// GetVitals returns app starts, screens and HTTP calls from the app's spans (sampled traces only).
func (s *Service) GetVitals(ctx context.Context, a Actor, orgID, appID uuid.UUID, f VitalsFilter) (Vitals, error) {
	if f.Days == 0 {
		f.Days = 7
	}
	switch {
	case f.Days < 1 || f.Days > 30:
		return Vitals{}, fmt.Errorf("%w: the period is 1 to 30 days", ErrInvalidArgument)
	case f.Platform != "" && !slices.Contains(platforms, f.Platform):
		return Vitals{}, fmt.Errorf("%w: the platform is android or ios", ErrInvalidArgument)
	case !utf8.ValidString(f.Version) || utf8.RuneCountInString(f.Version) > 64:
		return Vitals{}, fmt.Errorf("%w: a release is at most 64 characters", ErrInvalidArgument)
	}
	since := pgtype.Timestamptz{Time: time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 1-f.Days), Valid: true}
	var out Vitals
	err := s.as(ctx, a, orgID, needMonitoringRead, "monitoring.vitals", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		if err := q.ExploreTimeout(ctx); err != nil {
			return err
		}
		starts, err := q.VitalsStarts(ctx, tenantstore.VitalsStartsParams{OrgID: orgID, AppID: appID, Since: since, Version: f.Version, Platform: f.Platform})
		if err == nil {
			for _, r := range starts {
				v := VitalStart{Op: r.Op, Count: r.N, P50: r.P50, P75: r.P75, P95: r.P95}
				if !r.Total {
					v.Version = r.AppVersion
				}
				out.Starts = append(out.Starts, v)
			}
			var screens []tenantstore.VitalsScreensRow
			screens, err = q.VitalsScreens(ctx, tenantstore.VitalsScreensParams{OrgID: orgID, AppID: appID, Since: since, Version: f.Version, Platform: f.Platform})
			for _, r := range screens {
				out.Screens = append(out.Screens, VitalScreen{Screen: r.Description, Loads: r.Loads, P50: r.P50, P95: r.P95, Frames: r.Frames, Slow: r.Slow, Frozen: r.Frozen})
			}
		}
		if err == nil {
			var calls []tenantstore.VitalsHTTPRow
			calls, err = q.VitalsHTTP(ctx, tenantstore.VitalsHTTPParams{OrgID: orgID, AppID: appID, Since: since, Version: f.Version, Platform: f.Platform})
			for _, r := range calls {
				out.Calls = append(out.Calls, VitalCall{Host: r.Host, Description: r.Description, Calls: r.Calls, Failed: r.Failed, P50: r.P50, P95: r.P95})
			}
		}
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "57014" {
			return fmt.Errorf("%w: this took too long; pick a shorter period or one release", ErrInvalidArgument)
		}
		if err != nil {
			return fmt.Errorf("vitals: %w", err)
		}
		return nil
	})
	return out, err
}
