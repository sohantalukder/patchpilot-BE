package tenancy

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/riverqueue/river"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/domain/storerelease"
	"github.com/sohantalukder/patchpilot/internal/platform/sealing"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

var (
	// ErrStoreKeysOff means this server has no STORE_CREDENTIAL_KEY, so store keys can't be saved.
	ErrStoreKeysOff = errors.New("saving store keys is not configured on this server; use the CLI with your own key")
	// ErrNoStoreKey means the action needs a saved store key and this app platform has none.
	ErrNoStoreKey = errors.New("no store key is saved for this platform; connect one, or use the CLI with your own key")
)

// StoreConnection is one app platform's store settings, without the key.
type StoreConnection struct {
	Platform string
	Kind     string // google_play or app_store_connect
	// Status is none (no saved key), unchecked, ok or failing.
	Status             string
	CredentialHint     string
	CredentialSetAt    time.Time
	LastError          string
	LastCheckedAt      time.Time
	LastSyncedAt       time.Time
	ProductionApproval bool
}

// StoreKey is a key to save: a Play service account key file for android,
// an App Store Connect team key for ios.
type StoreKey struct {
	PlayServiceAccount []byte
	AppStore           *storerelease.AppStoreKey
}

// SetStoreKeys turns stored store keys on: sealer seals them for the worker.
// Without it, connecting answers ErrStoreKeysOff and the CLI-only mode works.
func (s *Service) SetStoreKeys(sealer *sealing.Sealer) { s.storeKeys = sealer }

// StoreKeysEnabled reports whether keys can be saved here.
func (s *Service) StoreKeysEnabled() bool { return s.storeKeys != nil }

// ListStoreConnections returns the store settings of every platform of the
// app. A platform nobody set up has no key and production approval on. Not
// paged: at most one connection per platform.
func (s *Service) ListStoreConnections(ctx context.Context, a Actor, orgID, appID uuid.UUID) ([]StoreConnection, error) {
	var out []StoreConnection
	err := s.as(ctx, a, orgID, needStoreRead, "store_connection.list", func(q *tenantstore.Queries, _ member) error {
		var err error
		out, err = storeConnections(ctx, q, orgID, appID)
		return err
	})
	return out, err
}

// ConnectStore saves (or replaces) a platform's store key, sealed to its
// connection row, after checking it with the store client offline. The
// worker then verifies it with a read-only store call.
func (s *Service) ConnectStore(ctx context.Context, identityID, orgID, appID uuid.UUID, platform string, key StoreKey) (StoreConnection, error) {
	if s.storeKeys == nil {
		return StoreConnection{}, ErrStoreKeysOff
	}
	var cred storerelease.Credential
	var err error
	switch {
	case platform == "android" && key.PlayServiceAccount != nil && key.AppStore == nil:
		cred, err = storerelease.CheckPlay(ctx, key.PlayServiceAccount)
	case platform == "ios" && key.AppStore != nil && key.PlayServiceAccount == nil:
		cred, err = storerelease.CheckAppStore(*key.AppStore)
	default:
		return StoreConnection{}, fmt.Errorf("%w: android takes a Play service account key, ios an App Store Connect key", ErrInvalidArgument)
	}
	if err != nil {
		return StoreConnection{}, fmt.Errorf("%w: %w", ErrInvalidArgument, err)
	}
	var out StoreConnection
	err = s.withMember(ctx, identityID, orgID, authz.StoreConnect, "store_connection.connect", func(q *tenantstore.Queries, m member) error {
		c, err := lockStoreConnection(ctx, q, m, appID, platform)
		if err != nil {
			return err
		}
		if err := q.SetStoreCredential(ctx, tenantstore.SetStoreCredentialParams{OrgID: orgID, ID: c.ID,
			CredentialSealed: s.storeKeys.Seal(cred.Plain, c.ID), CredentialHint: pgtype.Text{String: cred.Hint, Valid: true}}); err != nil {
			return fmt.Errorf("set store key: %w", err)
		}
		action := "store_connection.connect"
		if c.CredentialSetAt.Valid {
			action = "store_connection.replace"
		}
		if err := audit(ctx, q, m, action, "success", "store_connection", c.ID); err != nil {
			return err
		}
		if err := s.insertJob(ctx, q, storerelease.VerifyArgs{OrgID: orgID, ConnectionID: c.ID}, nil); err != nil {
			return err
		}
		out, err = storeConnection(ctx, q, orgID, appID, platform)
		return err
	})
	return out, err
}

// DisconnectStore removes a platform's saved key. Its production approval
// setting stays.
func (s *Service) DisconnectStore(ctx context.Context, identityID, orgID, appID uuid.UUID, platform string) (StoreConnection, error) {
	var out StoreConnection
	err := s.withMember(ctx, identityID, orgID, authz.StoreConnect, "store_connection.remove", func(q *tenantstore.Queries, m member) error {
		c, err := lockStoreConnection(ctx, q, m, appID, platform)
		if err != nil {
			return err
		}
		if !c.CredentialSetAt.Valid {
			return ErrNotFound
		}
		if err := q.ClearStoreCredential(ctx, tenantstore.ClearStoreCredentialParams{OrgID: orgID, ID: c.ID}); err != nil {
			return fmt.Errorf("clear store key: %w", err)
		}
		if err := audit(ctx, q, m, "store_connection.remove", "success", "store_connection", c.ID); err != nil {
			return err
		}
		out, err = storeConnection(ctx, q, orgID, appID, platform)
		return err
	})
	return out, err
}

// SetStoreProductionApproval turns the second-approver rule for a
// platform's production store actions on or off. Like a channel's approval
// rule, only owners change it.
func (s *Service) SetStoreProductionApproval(ctx context.Context, identityID, orgID, appID uuid.UUID, platform string, required bool) (StoreConnection, error) {
	var out StoreConnection
	err := s.withMember(ctx, identityID, orgID, authz.StoreConnect, "store_connection.approval", func(q *tenantstore.Queries, m member) error {
		if m.role != authz.Owner {
			return ErrPermissionDenied
		}
		c, err := lockStoreConnection(ctx, q, m, appID, platform)
		if err != nil {
			return err
		}
		if err := q.SetStoreProductionApproval(ctx, tenantstore.SetStoreProductionApprovalParams{OrgID: orgID, ID: c.ID, ProductionApproval: required}); err != nil {
			return fmt.Errorf("set production approval: %w", err)
		}
		if err := audit(ctx, q, m, "store_connection.approval", "success", "store_connection", c.ID); err != nil {
			return err
		}
		out, err = storeConnection(ctx, q, orgID, appID, platform)
		return err
	})
	return out, err
}

// SyncStore queues a status sync of a platform's releases with its saved key.
func (s *Service) SyncStore(ctx context.Context, identityID, orgID, appID uuid.UUID, platform string) error {
	if s.storeKeys == nil {
		return ErrStoreKeysOff
	}
	return s.withMember(ctx, identityID, orgID, authz.StoreManage, "store_connection.sync", func(q *tenantstore.Queries, m member) error {
		c, err := keyedConnection(ctx, q, orgID, appID, platform)
		if err != nil {
			return err
		}
		opts := &river.InsertOpts{UniqueOpts: river.UniqueOpts{ByArgs: true, ByPeriod: time.Minute}}
		if err := s.insertJob(ctx, q, storerelease.SyncArgs{OrgID: orgID, ConnectionID: c.ID}, opts); err != nil {
			return err
		}
		return audit(ctx, q, m, "store_connection.sync", "success", "store_connection", c.ID)
	})
}

var (
	needStoreRead   = need{perm: authz.StoreRead, scope: ScopeStoreRead}
	needStoreManage = need{perm: authz.StoreManage, scope: ScopeStoreWrite}
)

// lockStoreConnection creates the platform's settings row if needed and locks it.
func lockStoreConnection(ctx context.Context, q *tenantstore.Queries, m member, appID uuid.UUID, platform string) (tenantstore.LockStoreConnectionRow, error) {
	if err := appHasPlatform(ctx, q, m.orgID, appID, platform); err != nil {
		return tenantstore.LockStoreConnectionRow{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return tenantstore.LockStoreConnectionRow{}, err
	}
	if err := q.EnsureStoreConnection(ctx, tenantstore.EnsureStoreConnectionParams{ID: id, OrgID: m.orgID, AppID: appID, Platform: platform,
		Kind: storerelease.KindFor(platform), CreatedBy: m.identityID}); err != nil {
		return tenantstore.LockStoreConnectionRow{}, fmt.Errorf("ensure store connection: %w", err)
	}
	c, err := q.LockStoreConnection(ctx, tenantstore.LockStoreConnectionParams{OrgID: m.orgID, AppID: appID, Platform: platform})
	if err != nil {
		return c, fmt.Errorf("lock store connection: %w", err)
	}
	return c, nil
}

// keyedConnection is the platform's settings row, which must hold a saved key.
func keyedConnection(ctx context.Context, q *tenantstore.Queries, orgID, appID uuid.UUID, platform string) (tenantstore.GetStoreConnectionSettingsRow, error) {
	if err := appHasPlatform(ctx, q, orgID, appID, platform); err != nil {
		return tenantstore.GetStoreConnectionSettingsRow{}, err
	}
	c, err := q.GetStoreConnectionSettings(ctx, tenantstore.GetStoreConnectionSettingsParams{OrgID: orgID, AppID: appID, Platform: platform})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !c.CredentialSetAt.Valid) {
		return c, ErrNoStoreKey
	}
	if err != nil {
		return c, fmt.Errorf("get store connection: %w", err)
	}
	return c, nil
}

// productionApproval reports the platform's approval rule: on unless an owner turned it off.
func productionApproval(ctx context.Context, q *tenantstore.Queries, orgID, appID uuid.UUID, platform string) (bool, error) {
	c, err := q.GetStoreConnectionSettings(ctx, tenantstore.GetStoreConnectionSettingsParams{OrgID: orgID, AppID: appID, Platform: platform})
	if errors.Is(err, pgx.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("get store connection: %w", err)
	}
	return c.ProductionApproval, nil
}

func appHasPlatform(ctx context.Context, q *tenantstore.Queries, orgID, appID uuid.UUID, platform string) error {
	app, err := loadApp(ctx, q, orgID, appID)
	if err != nil {
		return err
	}
	if _, ok := app.Platforms[platform]; !ok {
		return fmt.Errorf("%w: this app has no %q platform", ErrInvalidArgument, platform)
	}
	return nil
}

func storeConnections(ctx context.Context, q *tenantstore.Queries, orgID, appID uuid.UUID) ([]StoreConnection, error) {
	app, err := loadApp(ctx, q, orgID, appID)
	if err != nil {
		return nil, err
	}
	rows, err := q.ListStoreConnections(ctx, tenantstore.ListStoreConnectionsParams{OrgID: orgID, AppID: appID})
	if err != nil {
		return nil, fmt.Errorf("list store connections: %w", err)
	}
	var out []StoreConnection
	for _, platform := range []string{"android", "ios"} {
		if _, ok := app.Platforms[platform]; !ok {
			continue
		}
		c := StoreConnection{Platform: platform, Kind: storerelease.KindFor(platform), Status: "none", ProductionApproval: true}
		for _, r := range rows {
			if r.Platform == platform {
				c = StoreConnection{Platform: platform, Kind: r.Kind, Status: r.Status, CredentialHint: r.CredentialHint.String,
					CredentialSetAt: r.CredentialSetAt.Time, LastError: r.LastError.String, LastCheckedAt: r.LastCheckedAt.Time,
					LastSyncedAt: r.LastSyncedAt.Time, ProductionApproval: r.ProductionApproval}
			}
		}
		out = append(out, c)
	}
	return out, nil
}

func storeConnection(ctx context.Context, q *tenantstore.Queries, orgID, appID uuid.UUID, platform string) (StoreConnection, error) {
	list, err := storeConnections(ctx, q, orgID, appID)
	for _, c := range list {
		if c.Platform == platform {
			return c, err
		}
	}
	return StoreConnection{}, errors.Join(err, ErrNotFound)
}
