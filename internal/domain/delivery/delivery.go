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
	none := Answer{Status: NoUpdate}
	ch, err := q.FindChannel(ctx, deliverystore.FindChannelParams{OrgID: r.OrgID, AppID: r.AppID, Name: r.Channel})
	if errors.Is(err, pgx.ErrNoRows) {
		return none, nil
	}
	if err != nil {
		return Answer{}, fmt.Errorf("find channel: %w", err)
	}
	step, err := q.LatestPublished(ctx, deliverystore.LatestPublishedParams{OrgID: r.OrgID, AppID: r.AppID, Platform: r.Platform, RuntimeID: r.RuntimeID, ChannelID: ch})
	if errors.Is(err, pgx.ErrNoRows) {
		return none, nil
	}
	if err != nil {
		return Answer{}, fmt.Errorf("latest step: %w", err)
	}
	now := s.now()
	if !now.Before(step.ExpiresAt.Time) {
		s.log.WarnContext(ctx, "latest deployment step expired; serving no update", "deployment_id", step.DeploymentID, "generation", step.Generation)
		return none, nil
	}
	rootExpiry, err := q.LatestRootExpiry(ctx, deliverystore.LatestRootExpiryParams{OrgID: r.OrgID, AppID: r.AppID})
	if err != nil {
		return Answer{}, fmt.Errorf("root expiry: %w", err)
	}
	if !now.Before(rootExpiry.Time) {
		s.log.WarnContext(ctx, "trust root expired; serving no update", "app_id", r.AppID)
		return none, nil
	}
	if step.Generation <= r.Generation {
		return none, nil
	}
	roots, err := q.RootsAfter(ctx, deliverystore.RootsAfterParams{OrgID: r.OrgID, AppID: r.AppID, Version: r.RootVersion})
	if err != nil {
		return Answer{}, fmt.Errorf("roots: %w", err)
	}
	var rootEnvs [][]byte
	for _, root := range roots {
		rootEnvs = append(rootEnvs, root.Envelope)
	}
	if step.Action == signing.ActionWithdraw {
		return Answer{Status: Withdrawn, Deployment: step.Envelope, Roots: rootEnvs}, nil
	}
	if step.State != "active" {
		return none, nil // paused: not offered to installations that don't have it yet
	}
	if !signing.Eligible(signing.Bucket(r.AppID.String(), r.Channel, step.RolloutSeed, r.InstallationID), int(step.BasisPoints)) {
		return none, nil
	}
	upd, err := q.SignedUpdate(ctx, deliverystore.SignedUpdateParams{OrgID: r.OrgID, AppID: r.AppID, ID: step.UpdateID})
	if err != nil {
		return Answer{}, fmt.Errorf("signed update: %w", err)
	}
	m, err := signing.ParseManifest(upd.Payload)
	if err != nil {
		return Answer{}, fmt.Errorf("stored manifest: %w", err)
	}
	out := Answer{Status: UpdateAvailable, Deployment: step.Envelope, Content: upd.Envelope, Roots: rootEnvs}
	for _, a := range m.Artifacts {
		url, exp, err := s.store.PresignDownload(ctx, artifacts.VerifiedKey(r.OrgID, a.SHA256), DownloadTTL)
		if err != nil {
			return Answer{}, err
		}
		out.Downloads = append(out.Downloads, Download{Path: a.Path, URL: url, SHA256: a.SHA256, SizeBytes: a.SizeBytes, ExpiresAt: exp})
	}
	return out, nil
}
