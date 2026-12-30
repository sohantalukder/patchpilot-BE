package tenancy

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/fingerprint"
	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// App is one product registered in an organization (ADR-0012).
type App struct {
	ID        uuid.UUID
	Name      string
	Slug      string
	Framework string
	CreatedAt time.Time
	// RecordCountry is whether event batches store the country looked up from their address (on by default).
	// Set by GetApp and the app setters only.
	RecordCountry bool
	// Platforms maps "android" or "ios" to the store ID (application ID or bundle ID).
	Platforms map[string]string
	// Channels is set by GetApp only.
	Channels []Channel
}

// Channel is where updates for an app go. "production" is protected.
type Channel struct {
	ID        uuid.UUID
	Name      string
	Protected bool
	CreatedAt time.Time
}

// NewApp is what CreateApp needs.
type NewApp struct {
	Name string
	Slug string
	// Framework is one of Frameworks; empty means react_native.
	Framework string
	Platforms map[string]string
}

// defaultChannels are created with every app; production is protected.
var defaultChannels = []struct {
	name      string
	protected bool
}{{"production", true}, {"staging", false}}

var (
	slugPattern    = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,38}[a-z0-9]$`)
	storeIDPattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*(\.[A-Za-z0-9_-]+)+$`)
)

var (
	needAppsRead   = need{perm: authz.AppsRead, scope: ScopeAppsRead}
	needAppsManage = need{perm: authz.AppsManage}
)

// CreateApp registers an app with its platforms and default channels (owners and admins).
func (s *Service) CreateApp(ctx context.Context, a Actor, orgID uuid.UUID, in NewApp) (App, error) {
	name, err := orgName(in.Name)
	if err != nil {
		return App{}, fmt.Errorf("%w: app name must be 1 to 100 characters without control characters", ErrInvalidArgument)
	}
	if !slugPattern.MatchString(in.Slug) {
		return App{}, fmt.Errorf("%w: slug must be 3 to 40 lowercase letters, digits or '-', starting and ending with a letter or digit", ErrInvalidArgument)
	}
	if in.Framework == "" {
		in.Framework = FrameworkReactNative
	}
	if !validFramework(in.Framework) {
		return App{}, fmt.Errorf("%w: framework must be one of react_native, flutter, native, kotlin_multiplatform", ErrInvalidArgument)
	}
	if len(in.Platforms) == 0 {
		return App{}, fmt.Errorf("%w: register at least one platform (android or ios)", ErrInvalidArgument)
	}
	for platform, storeID := range in.Platforms {
		if platform != fingerprint.Android && platform != fingerprint.IOS {
			return App{}, fmt.Errorf("%w: platform must be android or ios", ErrInvalidArgument)
		}
		if len(storeID) > 155 || !storeIDPattern.MatchString(storeID) {
			return App{}, fmt.Errorf("%w: %s store ID must look like com.example.app", ErrInvalidArgument, platform)
		}
	}
	var out App
	err = s.as(ctx, a, orgID, needAppsManage, "app.create", func(q *tenantstore.Queries, m member) error {
		if err := allowApp(ctx, q, orgID); err != nil {
			return err
		}
		row, err := q.InsertApp(ctx, tenantstore.InsertAppParams{OrgID: orgID, Name: name, Slug: in.Slug, Framework: in.Framework, CreatedBy: m.identityID})
		if isUniqueViolation(err) {
			return fmt.Errorf("%w: an app with slug %q already exists in this organization", ErrAlreadyExists, in.Slug)
		}
		if err != nil {
			return fmt.Errorf("insert app: %w", err)
		}
		for platform, storeID := range in.Platforms {
			if err := q.InsertAppPlatform(ctx, tenantstore.InsertAppPlatformParams{OrgID: orgID, AppID: row.ID, Platform: platform, StoreID: storeID}); err != nil {
				return fmt.Errorf("insert platform: %w", err)
			}
		}
		for _, c := range defaultChannels {
			if err := q.InsertChannel(ctx, tenantstore.InsertChannelParams{OrgID: orgID, AppID: row.ID, Name: c.name, Protected: c.protected}); err != nil {
				return fmt.Errorf("insert channel: %w", err)
			}
		}
		out = App{ID: row.ID, Name: row.Name, Slug: row.Slug, Framework: row.Framework, CreatedAt: row.CreatedAt.Time, Platforms: in.Platforms}
		return audit(ctx, q, m, "app.create", "success", "app", row.ID)
	})
	return out, err
}

// ListApps lists one page of the organization's apps by name with their
// platforms, only those on platform when it is set ("ios", "android"), and the
// token for the next page ("" at the end).
func (s *Service) ListApps(ctx context.Context, a Actor, orgID uuid.UUID, platform string, p paging.Request) ([]App, string, error) {
	ak, aid, err := paging.TextArgs(p.Token)
	limit, search, err := checkPage(p, 200, err)
	if err != nil {
		return nil, "", err
	}
	var out []App
	var next string
	err = s.as(ctx, a, orgID, needAppsRead, "app.list", func(q *tenantstore.Queries, _ member) error {
		rows, err := q.ListApps(ctx, tenantstore.ListAppsParams{OrgID: orgID, Platform: platform, AfterKey: ak, AfterID: aid, Search: search, MaxRows: limit + 1})
		if err != nil {
			return fmt.Errorf("list apps: %w", err)
		}
		rows, next = paging.Trim(rows, limit, func(r tenantstore.ListAppsRow) string { return paging.TextToken(r.SortKey, r.ID) })
		ids := make([]uuid.UUID, len(rows))
		for i, r := range rows {
			ids[i] = r.ID
			out = append(out, App{ID: r.ID, Name: r.Name, Slug: r.Slug, Framework: r.Framework, CreatedAt: r.CreatedAt.Time, Platforms: map[string]string{}})
		}
		platforms, err := q.ListAppPlatforms(ctx, tenantstore.ListAppPlatformsParams{OrgID: orgID, AppIds: ids})
		if err != nil {
			return fmt.Errorf("list platforms: %w", err)
		}
		for _, p := range platforms {
			for i := range out {
				if out[i].ID == p.AppID {
					out[i].Platforms[p.Platform] = p.StoreID
				}
			}
		}
		return nil
	})
	return out, next, err
}

// GetApp returns one app with its platforms and channels.
func (s *Service) GetApp(ctx context.Context, a Actor, orgID, appID uuid.UUID) (App, error) {
	var out App
	err := s.as(ctx, a, orgID, needAppsRead, "app.get", func(q *tenantstore.Queries, _ member) error {
		var err error
		out, err = loadApp(ctx, q, orgID, appID)
		if err != nil {
			return err
		}
		channels, err := q.ListChannels(ctx, tenantstore.ListChannelsParams{OrgID: orgID, AppID: appID})
		if err != nil {
			return fmt.Errorf("list channels: %w", err)
		}
		for _, c := range channels {
			out.Channels = append(out.Channels, Channel{ID: c.ID, Name: c.Name, Protected: c.Protected, CreatedAt: c.CreatedAt.Time})
		}
		return nil
	})
	return out, err
}

// loadApp reads one app and its platforms inside an authorized transaction.
func loadApp(ctx context.Context, q *tenantstore.Queries, orgID, appID uuid.UUID) (App, error) {
	row, err := q.GetApp(ctx, tenantstore.GetAppParams{OrgID: orgID, AppID: appID})
	if err != nil {
		return App{}, notFound(err, "get app")
	}
	app := App{ID: row.ID, Name: row.Name, Slug: row.Slug, Framework: row.Framework, CreatedAt: row.CreatedAt.Time, RecordCountry: row.RecordCountry, Platforms: map[string]string{}}
	platforms, err := q.ListAppPlatforms(ctx, tenantstore.ListAppPlatformsParams{OrgID: orgID, AppIds: []uuid.UUID{appID}})
	if err != nil {
		return App{}, fmt.Errorf("list platforms: %w", err)
	}
	for _, p := range platforms {
		app.Platforms[p.Platform] = p.StoreID
	}
	return app, nil
}

// SetChannelApproval turns a channel's two-person approval on or off (owners
// only, audited). The console confirms turning it off in a dialog. Turning it
// off also waives approval for the deployments waiting on the channel (each
// audited as deployment.approval_waived), so they can roll out.
func (s *Service) SetChannelApproval(ctx context.Context, identityID, orgID, appID, channelID uuid.UUID, required bool) (App, error) {
	var out App
	err := s.withMember(ctx, identityID, orgID, authz.AppsManage, "channel.approval", func(q *tenantstore.Queries, m member) error {
		if m.role != authz.Owner {
			return ErrPermissionDenied
		}
		n, err := q.SetChannelProtection(ctx, tenantstore.SetChannelProtectionParams{OrgID: orgID, AppID: appID, ID: channelID, Protected: required})
		if err != nil {
			return fmt.Errorf("set channel protection: %w", err)
		}
		if n != 1 {
			return ErrNotFound
		}
		if err := audit(ctx, q, m, "channel.approval", "success", "channel", channelID); err != nil {
			return err
		}
		if !required {
			waived, err := q.WaiveWaitingOnChannel(ctx, tenantstore.WaiveWaitingOnChannelParams{OrgID: orgID, AppID: appID, ChannelID: channelID})
			if err != nil {
				return fmt.Errorf("waive waiting deployments: %w", err)
			}
			for _, id := range waived {
				if err := audit(ctx, q, m, "deployment.approval_waived", "success", "deployment", id); err != nil {
					return err
				}
			}
		}
		out, err = loadApp(ctx, q, orgID, appID)
		return err
	})
	return out, err
}
