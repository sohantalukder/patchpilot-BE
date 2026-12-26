package tenancy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sohantalukder/patchpilot/internal/fingerprint"
	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// Runtime is a registered native runtime of one app and platform (ADR-0012). Immutable.
type Runtime struct {
	ID               uuid.UUID
	Platform         string
	Fingerprint      string
	FrameworkVersion string
	EngineVersion    string
	BuildVariant     string
	CreatedAt        time.Time
	ReleaseCount     int
}

// Release is a registered store build. Immutable.
type Release struct {
	ID          uuid.UUID
	Platform    string
	Version     string
	Build       string
	RuntimeID   uuid.UUID
	Fingerprint string
	CreatedBy   string // "identity" or "api_token"
	CreatedAt   time.Time
}

// NewRelease is a store build to register with the runtime it was built for.
type NewRelease struct {
	Platform string
	Version  string
	Build    string
	Runtime  fingerprint.Inputs
}

// Registered is the outcome of RegisterRelease.
type Registered struct {
	Release Release
	// NewRuntime is true when this call registered the runtime too.
	NewRuntime bool
}

var versionPattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+-]{0,31}$`)

var (
	// In P3 only the CLI registers releases, with an API token that has releases:write.
	needReleasesWrite = need{scope: ScopeReleasesWrite}
)

// RegisterRelease records a store build and, if new, its runtime, in one
// transaction. The server validates the runtime inputs and computes the
// fingerprint itself; a client never supplies it.
func (s *Service) RegisterRelease(ctx context.Context, a Actor, orgID, appID uuid.UUID, in NewRelease) (Registered, error) {
	if in.Platform != fingerprint.Android && in.Platform != fingerprint.IOS {
		return Registered{}, fmt.Errorf("%w: platform must be android or ios", ErrInvalidArgument)
	}
	if !versionPattern.MatchString(in.Version) || !versionPattern.MatchString(in.Build) {
		return Registered{}, fmt.Errorf("%w: version and build must be 1 to 32 letters, digits, '.', '+' or '-'", ErrInvalidArgument)
	}
	if err := in.Runtime.Validate(); err != nil {
		return Registered{}, fmt.Errorf("%w: %v", ErrInvalidArgument, err)
	}
	if in.Runtime.Platform != in.Platform {
		return Registered{}, fmt.Errorf("%w: the runtime inputs are for %s, not %s", ErrInvalidArgument, in.Runtime.Platform, in.Platform)
	}
	fp := fingerprint.Of(in.Runtime)

	var out Registered
	err := s.as(ctx, a, orgID, needReleasesWrite, "release.register", func(q *tenantstore.Queries, m member) error {
		if err := requireReactNative(ctx, q, orgID, appID); err != nil {
			return err
		}
		app, err := loadApp(ctx, q, orgID, appID)
		if err != nil {
			return err
		}
		if _, ok := app.Platforms[in.Platform]; !ok {
			return fmt.Errorf("%w: app %q has no %s platform", ErrInvalidArgument, app.Slug, in.Platform)
		}
		runtimeID, created, err := ensureRuntime(ctx, q, m, orgID, appID, fp, in.Runtime)
		if err != nil {
			return err
		}
		row, err := q.InsertRelease(ctx, tenantstore.InsertReleaseParams{
			OrgID: orgID, AppID: appID, Platform: in.Platform, RuntimeID: runtimeID,
			Version: in.Version, Build: in.Build, CreatedByType: m.actorTypeOrIdentity(), CreatedBy: m.identityID,
		})
		if isUniqueViolation(err) {
			return fmt.Errorf("%w: %s %s (%s) is already registered", ErrAlreadyExists, in.Platform, in.Version, in.Build)
		}
		if err != nil {
			return fmt.Errorf("insert release: %w", err)
		}
		out = Registered{NewRuntime: created, Release: Release{
			ID: row.ID, Platform: in.Platform, Version: in.Version, Build: in.Build, RuntimeID: runtimeID,
			Fingerprint: fp, CreatedBy: m.actorTypeOrIdentity(), CreatedAt: row.CreatedAt.Time,
		}}
		return audit(ctx, q, m, "release.register", "success", "release", row.ID)
	})
	return out, err
}

// RegisterRuntime registers a native runtime on its own, before its store build
// exists, so the build can embed the runtime ID (ADR-0016 §3). Registering an
// already known fingerprint returns the existing runtime with created false.
func (s *Service) RegisterRuntime(ctx context.Context, a Actor, orgID, appID uuid.UUID, in fingerprint.Inputs) (Runtime, bool, error) {
	if err := in.Validate(); err != nil {
		return Runtime{}, false, fmt.Errorf("%w: %v", ErrInvalidArgument, err)
	}
	fp := fingerprint.Of(in)
	var out Runtime
	var created bool
	err := s.as(ctx, a, orgID, needReleasesWrite, "runtime.register", func(q *tenantstore.Queries, m member) error {
		if err := requireReactNative(ctx, q, orgID, appID); err != nil {
			return err
		}
		app, err := loadApp(ctx, q, orgID, appID)
		if err != nil {
			return err
		}
		if _, ok := app.Platforms[in.Platform]; !ok {
			return fmt.Errorf("%w: app %q has no %s platform", ErrInvalidArgument, app.Slug, in.Platform)
		}
		id, isNew, err := ensureRuntime(ctx, q, m, orgID, appID, fp, in)
		if err != nil {
			return err
		}
		row, err := q.FindRuntime(ctx, tenantstore.FindRuntimeParams{OrgID: orgID, AppID: appID, Platform: in.Platform, Fingerprint: fp})
		if err != nil {
			return fmt.Errorf("find runtime: %w", err)
		}
		created = isNew
		out = Runtime{ID: id, Platform: in.Platform, Fingerprint: fp, FrameworkVersion: in.FrameworkVersion, EngineVersion: in.EngineVersion,
			BuildVariant: in.BuildVariant, CreatedAt: row.CreatedAt.Time}
		return nil
	})
	return out, created, err
}

// ensureRuntime returns the runtime with fingerprint fp, registering it if new.
func ensureRuntime(ctx context.Context, q *tenantstore.Queries, m member, orgID, appID uuid.UUID, fp string, in fingerprint.Inputs) (uuid.UUID, bool, error) {
	found, err := q.FindRuntime(ctx, tenantstore.FindRuntimeParams{OrgID: orgID, AppID: appID, Platform: in.Platform, Fingerprint: fp})
	if err == nil {
		return found.ID, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, fmt.Errorf("find runtime: %w", err)
	}
	row, err := q.InsertRuntime(ctx, tenantstore.InsertRuntimeParams{
		OrgID: orgID, AppID: appID, Platform: in.Platform, Fingerprint: fp, Inputs: json.RawMessage(fingerprint.Canonical(in)),
		FrameworkVersion: in.FrameworkVersion, EngineVersion: in.EngineVersion, BuildVariant: in.BuildVariant,
		CreatedByType: m.actorTypeOrIdentity(), CreatedBy: m.identityID,
	})
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("insert runtime: %w", err)
	}
	if err := audit(ctx, q, m, "runtime.register", "success", "runtime", row.ID); err != nil {
		return uuid.Nil, false, err
	}
	return row.ID, true, nil
}

// ListRuntimes lists one page of an app's runtimes, newest first, and the
// token for the next page ("" at the end).
func (s *Service) ListRuntimes(ctx context.Context, a Actor, orgID, appID uuid.UUID, p paging.Request) ([]Runtime, string, error) {
	bt, bid, err := paging.TimeArgs(p.Token)
	limit, search, err := checkPage(p, 200, err)
	if err != nil {
		return nil, "", err
	}
	var out []Runtime
	var next string
	err = s.as(ctx, a, orgID, needAppsRead, "runtime.list", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.ListRuntimes(ctx, tenantstore.ListRuntimesParams{OrgID: orgID, AppID: appID, BeforeTime: bt, BeforeID: bid, Search: search, MaxRows: limit + 1})
		if err != nil {
			return fmt.Errorf("list runtimes: %w", err)
		}
		rows, next = paging.Trim(rows, limit, func(r tenantstore.ListRuntimesRow) string { return paging.TimeToken(r.CreatedAt.Time, r.ID) })
		for _, r := range rows {
			out = append(out, Runtime{ID: r.ID, Platform: r.Platform, Fingerprint: r.Fingerprint, FrameworkVersion: r.FrameworkVersion,
				EngineVersion: r.EngineVersion, BuildVariant: r.BuildVariant, CreatedAt: r.CreatedAt.Time, ReleaseCount: int(r.ReleaseCount)})
		}
		return nil
	})
	return out, next, err
}

// ListReleases lists one page of an app's releases, newest first, and the
// token for the next page ("" at the end).
func (s *Service) ListReleases(ctx context.Context, a Actor, orgID, appID uuid.UUID, p paging.Request) ([]Release, string, error) {
	bt, bid, err := paging.TimeArgs(p.Token)
	limit, search, err := checkPage(p, 200, err)
	if err != nil {
		return nil, "", err
	}
	var out []Release
	var next string
	err = s.as(ctx, a, orgID, needAppsRead, "release.list", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.ListReleases(ctx, tenantstore.ListReleasesParams{OrgID: orgID, AppID: appID, BeforeTime: bt, BeforeID: bid, Search: search, MaxRows: limit + 1})
		if err != nil {
			return fmt.Errorf("list releases: %w", err)
		}
		rows, next = paging.Trim(rows, limit, func(r tenantstore.ListReleasesRow) string { return paging.TimeToken(r.CreatedAt.Time, r.ID) })
		for _, r := range rows {
			out = append(out, Release{ID: r.ID, Platform: r.Platform, Version: r.Version, Build: r.Build, RuntimeID: r.RuntimeID,
				Fingerprint: r.Fingerprint, CreatedBy: r.CreatedByType, CreatedAt: r.CreatedAt.Time})
		}
		return nil
	})
	return out, next, err
}
