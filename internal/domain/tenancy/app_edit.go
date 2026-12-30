package tenancy

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/fingerprint"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// AppEdit is what UpdateApp changes: the name, and platforms to add or whose
// store ID changes. Platforms not listed stay; none is ever removed.
type AppEdit struct {
	Name      string
	Platforms map[string]string
}

// UpdateApp renames an app and adds or edits its platforms (owners and admins,
// audited as app.update). The slug never changes: the CLI's patchpilot.json
// and console URLs use it (ADR-0040).
func (s *Service) UpdateApp(ctx context.Context, identityID, orgID, appID uuid.UUID, in AppEdit) (App, error) {
	name, err := orgName(in.Name)
	if err != nil {
		return App{}, fmt.Errorf("%w: app name must be 1 to 100 characters without control characters", ErrInvalidArgument)
	}
	if err := checkPlatforms(in.Platforms); err != nil {
		return App{}, err
	}
	var out App
	err = s.withMember(ctx, identityID, orgID, authz.AppsManage, "app.update", func(q *tenantstore.Queries, m member) error {
		n, err := q.RenameApp(ctx, tenantstore.RenameAppParams{OrgID: orgID, AppID: appID, Name: name})
		if err != nil {
			return fmt.Errorf("rename app: %w", err)
		}
		if n != 1 {
			return ErrNotFound
		}
		for platform, storeID := range in.Platforms {
			if err := q.UpsertAppPlatform(ctx, tenantstore.UpsertAppPlatformParams{OrgID: orgID, AppID: appID, Platform: platform, StoreID: storeID}); err != nil {
				return fmt.Errorf("save platform: %w", err)
			}
		}
		if err := audit(ctx, q, m, "app.update", "success", "app", appID); err != nil {
			return err
		}
		out, err = loadApp(ctx, q, orgID, appID)
		return err
	})
	return out, err
}

// checkPlatforms validates platform names and store IDs as CreateApp does.
func checkPlatforms(platforms map[string]string) error {
	for platform, storeID := range platforms {
		if platform != fingerprint.Android && platform != fingerprint.IOS {
			return fmt.Errorf("%w: platform must be android or ios", ErrInvalidArgument)
		}
		if len(storeID) > 155 || !storeIDPattern.MatchString(storeID) {
			return fmt.Errorf("%w: %s store ID must look like com.example.app", ErrInvalidArgument, platform)
		}
	}
	return nil
}

// showDeletedApps lets this transaction see apps waiting for their purge
// (the apps_live policy, ADR-0040).
func showDeletedApps(ctx context.Context, q *tenantstore.Queries) error {
	return set(ctx, q, "app.deleted_apps", "visible")
}

// DeleteApp schedules an app's purge 30 days ahead (ADR-0040). Owners only,
// typing the app's name exactly; audited as app.delete_requested. From then on
// the customer API can't see the app or any of its rows, except an owner's
// ListApps and RestoreApp. The delivery API keeps serving installed apps.
func (s *Service) DeleteApp(ctx context.Context, identityID, orgID, appID uuid.UUID, confirmName string) (time.Time, error) {
	var out time.Time
	err := s.withMember(ctx, identityID, orgID, authz.AppsManage, "app.delete_requested", func(q *tenantstore.Queries, m member) error {
		if m.role != authz.Owner {
			return ErrPermissionDenied
		}
		app, err := q.GetApp(ctx, tenantstore.GetAppParams{OrgID: orgID, AppID: appID})
		if err != nil {
			return notFound(err, "get app")
		}
		if confirmName != app.Name {
			return fmt.Errorf("%w: type the app's name exactly to confirm", ErrInvalidArgument)
		}
		if err := showDeletedApps(ctx, q); err != nil {
			return err
		}
		at, err := q.ScheduleAppDeletion(ctx, tenantstore.ScheduleAppDeletionParams{OrgID: orgID, AppID: appID})
		if err != nil {
			return notFound(err, "schedule app deletion")
		}
		out = at.Time
		return audit(ctx, q, m, "app.delete_requested", "success", "app", appID)
	})
	return out, err
}

// RestoreApp cancels an app's scheduled purge before it runs (owners only,
// audited as app.restored).
func (s *Service) RestoreApp(ctx context.Context, identityID, orgID, appID uuid.UUID) (App, error) {
	var out App
	err := s.withMember(ctx, identityID, orgID, authz.AppsManage, "app.restored", func(q *tenantstore.Queries, m member) error {
		if m.role != authz.Owner {
			return ErrPermissionDenied
		}
		if err := showDeletedApps(ctx, q); err != nil {
			return err
		}
		n, err := q.RestoreApp(ctx, tenantstore.RestoreAppParams{OrgID: orgID, AppID: appID})
		if err != nil {
			return fmt.Errorf("restore app: %w", err)
		}
		if n != 1 {
			return ErrNotFound
		}
		if err := audit(ctx, q, m, "app.restored", "success", "app", appID); err != nil {
			return err
		}
		out, err = loadApp(ctx, q, orgID, appID)
		return err
	})
	return out, err
}
