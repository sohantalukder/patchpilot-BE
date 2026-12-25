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

	"github.com/sohantalukder/patchpilot/internal/domain/artifacts"
	"github.com/sohantalukder/patchpilot/internal/platform/objstore"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// Artifact is one uploaded file of an update (ADR-0013).
type Artifact struct {
	ID              uuid.UUID
	Kind            artifacts.Kind
	SHA256          string
	SizeBytes       int64
	Status          string // awaiting_upload, verifying, verified, rejected, expired
	RejectReason    string
	MediaType       string
	ContentType     string // the declared type of a data resource
	BytecodeVersion *int32
	UploadExpiresAt time.Time
	CreatedAt       time.Time
	VerifiedAt      *time.Time
}

// ArtifactIntent is an artifact and, unless its content is already verified,
// where to upload it.
type ArtifactIntent struct {
	Artifact Artifact
	Upload   *objstore.Upload
}

// In P4.1 only the CLI uploads, with an API token that has artifacts:write.
var needArtifactsWrite = need{scope: ScopeArtifactsWrite}

// CreateArtifactIntent starts or restarts the upload of one file. Content
// already verified for this app needs no upload. Limits and the organization
// quota are checked under a per-organization lock, and an expiry job is
// scheduled in the same transaction.
func (s *Service) CreateArtifactIntent(ctx context.Context, a Actor, orgID, appID uuid.UUID, kind artifacts.Kind, sha256 string, size int64) (ArtifactIntent, error) {
	if kind == artifacts.DataResource {
		return ArtifactIntent{}, fmt.Errorf("%w: upload data resources with the data resource endpoint", ErrInvalidArgument)
	}
	return s.createIntent(ctx, a, orgID, appID, needArtifactsWrite, "artifact.intent", kind, "", sha256, size)
}

// createIntent is an upload intent for any kind; contentType is set for data resources only.
func (s *Service) createIntent(ctx context.Context, a Actor, orgID, appID uuid.UUID, n need, action string, kind artifacts.Kind, contentType, sha256 string, size int64) (ArtifactIntent, error) {
	if err := artifacts.Validate(kind, sha256, size); err != nil {
		return ArtifactIntent{}, fmt.Errorf("%w: %v", ErrInvalidArgument, err)
	}
	ct := pgtype.Text{String: contentType, Valid: contentType != ""}
	var out ArtifactIntent
	err := s.as(ctx, a, orgID, n, action, func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		if err := q.LockOrgArtifacts(ctx, orgID); err != nil {
			return fmt.Errorf("lock artifacts: %w", err)
		}
		existing, err := q.FindArtifactByDigest(ctx, tenantstore.FindArtifactByDigestParams{OrgID: orgID, AppID: appID, Sha256: sha256})
		found := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("find artifact: %w", err)
		}
		if found && (existing.Kind == string(artifacts.DataResource)) != (kind == artifacts.DataResource) {
			return fmt.Errorf("%w: this app already has these bytes as a %s; data resources and update files can't share content", ErrConflict, existing.Kind)
		}
		if found && existing.Status == "verified" && existing.ContentType != ct {
			return fmt.Errorf("%w: these bytes are already a verified %s resource", ErrConflict, existing.ContentType.String)
		}
		if found && existing.Status == "verified" {
			out = ArtifactIntent{Artifact: artifactOf(existing)}
			return nil
		}
		if found && existing.Status == "verifying" {
			return fmt.Errorf("%w: this content is being verified; check the artifact's status", ErrConflict)
		}
		if err := checkQuota(ctx, q, orgID, existing.ID, size); err != nil {
			return err
		}
		expires := time.Now().Add(artifacts.UploadTTL)
		var row tenantstore.Artifact
		if found {
			row, err = q.ReopenArtifact(ctx, tenantstore.ReopenArtifactParams{
				OrgID: orgID, ID: existing.ID, Kind: string(kind), ContentType: ct, SizeBytes: size, UploadExpiresAt: timestamptz(expires),
			})
		} else {
			row, err = q.InsertArtifact(ctx, tenantstore.InsertArtifactParams{
				OrgID: orgID, AppID: appID, Kind: string(kind), ContentType: ct, Sha256: sha256, SizeBytes: size, UploadExpiresAt: timestamptz(expires),
				CreatedByType: m.actorTypeOrIdentity(), CreatedBy: m.identityID,
			})
		}
		if err != nil {
			return fmt.Errorf("save artifact: %w", err)
		}
		up, err := s.staging.PresignUpload(ctx, artifacts.StagingKey(orgID, row.ID), size, artifacts.UploadTTL)
		if err != nil {
			return err
		}
		if err := s.insertJob(ctx, q, artifacts.ExpireArgs{OrgID: orgID, ArtifactID: row.ID}, &river.InsertOpts{ScheduledAt: expires.Add(artifacts.ExpiryDelay)}); err != nil {
			return err
		}
		out = ArtifactIntent{Artifact: artifactOf(row), Upload: &up}
		return audit(ctx, q, m, action, "success", "artifact", row.ID)
	})
	return out, err
}

// CompleteArtifactUpload hands an uploaded file to the worker for
// verification. Calling it again while verifying or after verification is
// harmless; an expired, rejected or never-opened intent needs a new intent.
func (s *Service) CompleteArtifactUpload(ctx context.Context, a Actor, orgID, appID, artifactID uuid.UUID) (Artifact, error) {
	return s.completeUpload(ctx, a, orgID, appID, artifactID, needArtifactsWrite, "artifact.complete", false)
}

// completeUpload starts verification of an artifact whose kind matches dataResource.
func (s *Service) completeUpload(ctx context.Context, a Actor, orgID, appID, artifactID uuid.UUID, n need, action string, dataResource bool) (Artifact, error) {
	var out Artifact
	err := s.as(ctx, a, orgID, n, action, func(q *tenantstore.Queries, m member) error {
		kind, err := q.GetArtifact(ctx, tenantstore.GetArtifactParams{OrgID: orgID, AppID: appID, ID: artifactID})
		if err != nil {
			return notFound(err, "get artifact")
		}
		if (kind.Kind == string(artifacts.DataResource)) != dataResource {
			return ErrNotFound
		}
		row, err := q.StartVerifying(ctx, tenantstore.StartVerifyingParams{OrgID: orgID, AppID: appID, ID: artifactID})
		if errors.Is(err, pgx.ErrNoRows) {
			cur, err := q.GetArtifact(ctx, tenantstore.GetArtifactParams{OrgID: orgID, AppID: appID, ID: artifactID})
			switch {
			case errors.Is(err, pgx.ErrNoRows):
				return ErrNotFound
			case err != nil:
				return fmt.Errorf("get artifact: %w", err)
			case cur.Status == "verifying" || cur.Status == "verified":
				out = artifactOf(cur)
				return nil
			}
			return fmt.Errorf("%w: this upload is %s; create a new upload intent", ErrConflict, statusWords(cur))
		}
		if err != nil {
			return fmt.Errorf("start verifying: %w", err)
		}
		if err := s.insertJob(ctx, q, artifacts.VerifyArgs{OrgID: orgID, ArtifactID: row.ID}, nil); err != nil {
			return err
		}
		out = artifactOf(row)
		return audit(ctx, q, m, action, "success", "artifact", row.ID)
	})
	return out, err
}

// GetArtifact returns one artifact of an app.
func (s *Service) GetArtifact(ctx context.Context, a Actor, orgID, appID, artifactID uuid.UUID) (Artifact, error) {
	var out Artifact
	err := s.as(ctx, a, orgID, needAppsRead, "artifact.get", func(q *tenantstore.Queries, _ member) error {
		row, err := q.GetArtifact(ctx, tenantstore.GetArtifactParams{OrgID: orgID, AppID: appID, ID: artifactID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get artifact: %w", err)
		}
		out = artifactOf(row)
		return nil
	})
	return out, err
}

func checkQuota(ctx context.Context, q *tenantstore.Queries, orgID, exceptID uuid.UUID, size int64) error {
	use, err := q.ArtifactUsage(ctx, tenantstore.ArtifactUsageParams{OrgID: orgID, ExceptID: exceptID})
	if err != nil {
		return fmt.Errorf("artifact usage: %w", err)
	}
	if use.Awaiting >= artifacts.MaxAwaiting {
		return fmt.Errorf("%w: at most %d uploads may be open at once; complete or let some expire", ErrQuotaExceeded, artifacts.MaxAwaiting)
	}
	if use.Bytes+size > artifacts.QuotaBytes {
		return fmt.Errorf("%w: this organization's artifact storage is limited to %d bytes", ErrQuotaExceeded, artifacts.QuotaBytes)
	}
	return nil
}

// insertJob adds a worker job in q's transaction, so it exists exactly when q's writes commit.
func (s *Service) insertJob(ctx context.Context, q *tenantstore.Queries, args river.JobArgs, opts *river.InsertOpts) error {
	tx, ok := q.Tx()
	if !ok {
		return errors.New("insert job: not in a transaction")
	}
	if _, err := s.jobs.InsertTx(ctx, tx, args, opts); err != nil {
		return fmt.Errorf("insert %s job: %w", args.Kind(), err)
	}
	return nil
}

func timestamptz(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

func statusWords(a tenantstore.Artifact) string {
	if a.Status == "awaiting_upload" {
		return "expired"
	}
	return a.Status
}

func artifactOf(r tenantstore.Artifact) Artifact {
	a := Artifact{
		ID: r.ID, Kind: artifacts.Kind(r.Kind), SHA256: r.Sha256, SizeBytes: r.SizeBytes, Status: r.Status,
		RejectReason: r.RejectReason.String, MediaType: r.MediaType.String, ContentType: r.ContentType.String,
		UploadExpiresAt: r.UploadExpiresAt.Time, CreatedAt: r.CreatedAt.Time,
	}
	if r.BytecodeVersion.Valid {
		a.BytecodeVersion = &r.BytecodeVersion.Int32
	}
	if r.VerifiedAt.Valid {
		a.VerifiedAt = &r.VerifiedAt.Time
	}
	return a
}
