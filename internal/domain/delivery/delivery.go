// Package delivery answers the public update check (ADR-0015 §7). It runs as
// pp_delivery_api, reads only published documents inside the tenant context
// of the request's organization, and never signs or changes anything. The
// signed documents in an answer are the only part a device trusts.
package delivery

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sohantalukder/patchpilot/internal/domain/artifacts"
	"github.com/sohantalukder/patchpilot/internal/platform/db"
	"github.com/sohantalukder/patchpilot/internal/platform/objstore"
	"github.com/sohantalukder/patchpilot/internal/signing"
	"github.com/sohantalukder/patchpilot/internal/store/deliverystore"
)

// Statuses of a check answer.
const (
	NoUpdate        = "no_update"
	UpdateAvailable = "update_available"
	Withdrawn       = "withdrawn"
)

// DownloadTTL is how long a download URL works.
const DownloadTTL = 15 * time.Minute

// Request is a device's check.
type Request struct {
	OrgID, AppID, RuntimeID uuid.UUID
	Platform, Channel       string
	InstallationID          string
	Generation, RootVersion int64
}

// Answer is what the device gets. Envelopes are the stored bytes, unchanged.
type Answer struct {
	Status     string
	Deployment []byte
	Content    []byte
	Roots      [][]byte
	Downloads  []Download
}

// Download is one artifact's presigned URL.
type Download struct {
	Path, URL, SHA256 string
	SizeBytes         int64
	ExpiresAt         time.Time
}

// Service answers checks.
type Service struct {
	pool  *pgxpool.Pool
	store *objstore.Store
	log   *slog.Logger
	now   func() time.Time
}

// NewService uses pool, which must connect as pp_delivery_api, and store,
// which holds delivery-api's read-only credential for verified objects.
func NewService(pool *pgxpool.Pool, store *objstore.Store, log *slog.Logger) *Service {
	return &Service{pool: pool, store: store, log: log, now: time.Now}
}

// Check decides what one installation should run. An error means
// temporarily_unavailable: the device keeps running what it runs.
func (s *Service) Check(ctx context.Context, r Request) (Answer, error) {
	var out Answer
	err := db.InTenantTx(ctx, s.pool, r.OrgID, func(tx pgx.Tx) error {
		var err error
		out, err = s.check(ctx, deliverystore.New(tx), r)
		return err
	})
	return out, err
}

func (s *Service) check(ctx context.Context, q *deliverystore.Queries, r Request) (Answer, error) {
	ch, err := q.FindChannel(ctx, deliverystore.FindChannelParams{OrgID: r.OrgID, AppID: r.AppID, Name: r.Channel})
	if errors.Is(err, pgx.ErrNoRows) {
		return Answer{Status: NoUpdate}, nil
	}
	if err != nil {
		return Answer{}, fmt.Errorf("find channel: %w", err)
	}
	row, err := q.LatestPublished(ctx, deliverystore.LatestPublishedParams{OrgID: r.OrgID, AppID: r.AppID, Platform: r.Platform,
		RuntimeID: uuid.NullUUID{UUID: r.RuntimeID, Valid: true}, ChannelID: ch})
	if errors.Is(err, pgx.ErrNoRows) {
		return Answer{Status: NoUpdate}, nil
	}
	if err != nil {
		return Answer{}, fmt.Errorf("latest step: %w", err)
	}
	step := published{DeploymentID: row.DeploymentID, Generation: row.Generation, Action: row.Action, BasisPoints: row.BasisPoints,
		Envelope: row.Envelope, ExpiresAt: row.ExpiresAt.Time, State: row.State, RolloutSeed: row.RolloutSeed}
	out, offer, err := s.decide(ctx, q, r.OrgID, r.AppID, r.Channel, r.InstallationID, r.Generation, r.RootVersion, step)
	if err != nil || !offer {
		return out, err
	}
	upd, err := q.SignedUpdate(ctx, deliverystore.SignedUpdateParams{OrgID: r.OrgID, AppID: r.AppID, ID: row.UpdateID.UUID})
	if err != nil {
		return Answer{}, fmt.Errorf("signed update: %w", err)
	}
	m, err := signing.ParseManifest(upd.Payload)
	if err != nil {
		return Answer{}, fmt.Errorf("stored manifest: %w", err)
	}
	out.Status, out.Content = UpdateAvailable, upd.Envelope
	for _, a := range m.Artifacts {
		if out.Downloads, err = s.presign(ctx, out.Downloads, r.OrgID, a); err != nil {
			return Answer{}, err
		}
	}
	return out, nil
}

// published is the latest published step of a code or data target.
type published struct {
	DeploymentID uuid.UUID
	Generation   int64
	Action       string
	BasisPoints  int32
	Envelope     []byte
	ExpiresAt    time.Time
	State        string
	RolloutSeed  string
}

// decide applies the checks of ADR-0015 §7 to a target's latest published
// step, in order: step expiry, root expiry, generation, withdrawal, paused,
// rollout bucket. offer means the step's content goes to this installation;
// the answer then carries the step envelope and newer roots.
func (s *Service) decide(ctx context.Context, q *deliverystore.Queries, orgID, appID uuid.UUID, channel, installationID string, generation, rootVersion int64, step published) (Answer, bool, error) {
	none := Answer{Status: NoUpdate}
	now := s.now()
	if !now.Before(step.ExpiresAt) {
		s.log.WarnContext(ctx, "latest deployment step expired; serving no update", "deployment_id", step.DeploymentID, "generation", step.Generation)
		return none, false, nil
	}
	rootExpiry, err := q.LatestRootExpiry(ctx, deliverystore.LatestRootExpiryParams{OrgID: orgID, AppID: appID})
	if err != nil {
		return Answer{}, false, fmt.Errorf("root expiry: %w", err)
	}
	if !now.Before(rootExpiry.Time) {
		s.log.WarnContext(ctx, "trust root expired; serving no update", "app_id", appID)
		return none, false, nil
	}
	if step.Generation <= generation {
		return none, false, nil
	}
	roots, err := q.RootsAfter(ctx, deliverystore.RootsAfterParams{OrgID: orgID, AppID: appID, Version: rootVersion})
	if err != nil {
		return Answer{}, false, fmt.Errorf("roots: %w", err)
	}
	var rootEnvs [][]byte
	for _, root := range roots {
		rootEnvs = append(rootEnvs, root.Envelope)
	}
	if step.Action == signing.ActionWithdraw {
		return Answer{Status: Withdrawn, Deployment: step.Envelope, Roots: rootEnvs}, false, nil
	}
	if step.State != "active" {
		return none, false, nil // paused: not offered to installations that don't have it yet
	}
	if !signing.Eligible(signing.Bucket(appID.String(), channel, step.RolloutSeed, installationID), int(step.BasisPoints)) {
		return none, false, nil
	}
	return Answer{Deployment: step.Envelope, Roots: rootEnvs}, true, nil
}

// presign adds a 15-minute download URL for one verified, content-addressed file.
func (s *Service) presign(ctx context.Context, dl []Download, orgID uuid.UUID, a signing.Artifact) ([]Download, error) {
	url, exp, err := s.store.PresignDownload(ctx, artifacts.VerifiedKey(orgID, a.SHA256), DownloadTTL)
	if err != nil {
		return nil, err
	}
	return append(dl, Download{Path: a.Path, URL: url, SHA256: a.SHA256, SizeBytes: a.SizeBytes, ExpiresAt: exp}), nil
}
