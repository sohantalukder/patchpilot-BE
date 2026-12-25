package staffroles

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/store/staffstore"
)

// platformReaders may see platform telemetry totals.
var platformReaders = []Role{Operations, Security, StaffAdmin}

// PlatformDay is one UTC day across every tenant: active installations,
// reporting apps and reporting organizations. It names no tenant.
type PlatformDay struct {
	Day                 time.Time
	ActiveInstallations int64
	Apps, Organizations int
	ComputedAt          time.Time
}

// PlatformUsage returns the last days days (1 to 90) of platform totals for
// operations, security and staff admins. A refusal is audited.
func (s *Service) PlatformUsage(ctx context.Context, actor uuid.UUID, days int) ([]PlatformDay, error) {
	if days < 1 || days > 90 {
		return nil, fmt.Errorf("%w: days must be 1 to 90", ErrInvalidArgument)
	}
	q := staffstore.New(s.pool)
	roles, err := s.Roles(ctx, actor)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(roles, func(r Role) bool { return slices.Contains(platformReaders, r) }) {
		if err := audit(ctx, q, actor, "platform.usage", "denied", uuid.Nil); err != nil {
			return nil, err
		}
		return nil, ErrPermissionDenied
	}
	since := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 1-days)
	rows, err := q.PlatformUsage(ctx, pgtype.Date{Time: since, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("platform usage: %w", err)
	}
	out := make([]PlatformDay, 0, len(rows))
	for _, r := range rows {
		out = append(out, PlatformDay{Day: r.Day.Time, ActiveInstallations: r.ActiveInstalls, Apps: int(r.Apps), Organizations: int(r.Orgs), ComputedAt: r.ComputedAt.Time})
	}
	return out, nil
}
