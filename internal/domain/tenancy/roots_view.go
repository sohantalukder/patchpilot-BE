package tenancy

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// SigningRoot is one stored root version as the console shows it: public
// key IDs and their roles, never key material (ADR-0025).
type SigningRoot struct {
	Version                                          int64
	CreatedAt, ExpiresAt                             time.Time
	Current                                          bool // the newest version, the one new signatures must match
	Keys                                             []SigningKey
	RootThreshold, ContentThreshold, DeployThreshold int
	Channels                                         []string // channels deployment keys may sign for
}

// SigningKey is one key a root lists: its ID (SHA-256 of the public key, as
// `patchpilot keys show` prints it) and the roles it holds.
type SigningKey struct {
	ID    string
	Roles []string // root, content, deployment
}

// ListRoots returns the app's root versions, newest first (any member). Not
// paged: roots rotate rarely (the query caps it at 100).
func (s *Service) ListRoots(ctx context.Context, a Actor, orgID, appID uuid.UUID) ([]SigningRoot, error) {
	var out []SigningRoot
	err := s.as(ctx, a, orgID, needAppsRead, "root.list", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.ListRoots(ctx, tenantstore.ListRootsParams{OrgID: orgID, AppID: appID})
		if err != nil {
			return fmt.Errorf("list roots: %w", err)
		}
		for i, row := range rows {
			r, err := parseStoredRoot(row.Version, row.Envelope)
			if err != nil {
				return err
			}
			v := SigningRoot{Version: row.Version, CreatedAt: row.CreatedAt.Time, ExpiresAt: row.ExpiresAt.Time, Current: i == 0,
				RootThreshold: r.Roles.Root.Threshold, ContentThreshold: r.Roles.Content.Threshold,
				DeployThreshold: r.Roles.Deployment.Threshold, Channels: r.Roles.Deployment.Channels}
			for _, id := range slices.Sorted(maps.Keys(r.Keys)) {
				k := SigningKey{ID: id}
				for role, ids := range map[string][]string{"root": r.Roles.Root.KeyIDs, "content": r.Roles.Content.KeyIDs, "deployment": r.Roles.Deployment.KeyIDs} {
					if slices.Contains(ids, id) {
						k.Roles = append(k.Roles, role)
					}
				}
				slices.Sort(k.Roles)
				v.Keys = append(v.Keys, k)
			}
			out = append(out, v)
		}
		return nil
	})
	return out, err
}
