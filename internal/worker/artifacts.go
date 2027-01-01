package worker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/sohantalukder/patchpilot/internal/domain/artifacts"
	"github.com/sohantalukder/patchpilot/internal/platform/objstore"
	"github.com/sohantalukder/patchpilot/internal/store/workerstore"
)

type artifactJobs struct {
	pool  *pgxpool.Pool
	store *objstore.Store
	log   *slog.Logger
}

// verifyWorker checks an uploaded artifact and stores it immutably (ADR-0013 §3).
type verifyWorker struct {
	river.WorkerDefaults[artifacts.VerifyArgs]
	artifactJobs
}

func (w *verifyWorker) Work(ctx context.Context, job *river.Job[artifacts.VerifyArgs]) error {
	org, id := job.Args.OrgID, job.Args.ArtifactID
	var a workerstore.GetArtifactRow
	err := inTenant(ctx, w.pool, org, func(q *workerstore.Queries) error {
		var err error
		a, err = q.GetArtifact(ctx, workerstore.GetArtifactParams{OrgID: org, ID: id})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get artifact: %w", err)
	}
	if a.Status != "verifying" {
		return nil
	}

	content, reason, err := w.verify(ctx, a)
	if err != nil {
		if job.Attempt < job.MaxAttempts {
			return err
		}
		w.log.Error("artifact verification failed for good", "artifact_id", id, "error", err)
		reason = "could not be verified; upload it again"
	}
	jobRef := "job-" + strconv.FormatInt(job.ID, 10)
	err = inTenant(ctx, w.pool, org, func(q *workerstore.Queries) error {
		var n int64
		var err error
		outcome, action := "success", "artifact.verify"
		if reason != "" {
			outcome, action = "failure", "artifact.reject"
			n, err = q.MarkRejected(ctx, workerstore.MarkRejectedParams{OrgID: org, ID: id, Reason: reason})
		} else {
			p := workerstore.MarkVerifiedParams{OrgID: org, ID: id, MediaType: content.MediaType}
			if content.BytecodeVersion != nil {
				p.BytecodeVersion = pgtype.Int4{Int32: *content.BytecodeVersion, Valid: true}
			}
			n, err = q.MarkVerified(ctx, p)
			if err == nil && n > 0 && content.Screen != nil {
				err = q.InsertScreenDoc(ctx, workerstore.InsertScreenDocParams{OrgID: org, ArtifactID: id, Doc: content.Screen})
			}
		}
		if err != nil || n == 0 {
			return err
		}
		return q.InsertSystemAuditEvent(ctx, workerstore.InsertSystemAuditEventParams{
			OrgID: org, Action: action, Outcome: outcome, RequestID: jobRef, ArtifactID: id,
		})
	})
	if err != nil {
		return fmt.Errorf("record verification: %w", err)
	}
	w.deleteStaged(ctx, org, id)
	return nil
}

// verify returns what the bytes are, or a reason to reject them (safe to show
// the customer), or an error worth retrying.
func (w *verifyWorker) verify(ctx context.Context, a workerstore.GetArtifactRow) (artifacts.Content, string, error) {
	f, err := os.CreateTemp("", "artifact-*")
	if err != nil {
		return artifacts.Content{}, "", fmt.Errorf("temp file: %w", err)
	}
	defer func() { _ = f.Close(); _ = os.Remove(f.Name()) }()

	h := sha256.New()
	n, err := w.store.ReadStaged(ctx, artifacts.StagingKey(a.OrgID, a.ID), io.MultiWriter(f, h), a.SizeBytes)
	switch {
	case errors.Is(err, objstore.ErrNotFound):
		return artifacts.Content{}, "nothing was uploaded", nil
	case err != nil:
		return artifacts.Content{}, "", err
	case n != a.SizeBytes:
		return artifacts.Content{}, fmt.Sprintf("the upload is not %d bytes long", a.SizeBytes), nil
	case hex.EncodeToString(h.Sum(nil)) != a.Sha256:
		return artifacts.Content{}, "the upload does not match the declared SHA-256", nil
	}

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return artifacts.Content{}, "", err
	}
	var content artifacts.Content
	if artifacts.Kind(a.Kind) == artifacts.DataResource {
		content, err = artifacts.CheckResource(a.ContentType.String, f)
	} else {
		content, err = artifacts.Check(artifacts.Kind(a.Kind), f)
	}
	if errors.Is(err, artifacts.ErrRejected) {
		return artifacts.Content{}, strings.TrimPrefix(err.Error(), artifacts.ErrRejected.Error()+": "), nil
	}
	if err != nil {
		return artifacts.Content{}, "", err
	}

	// Store the bytes that were hashed, never the staging object by reference,
	// so a re-upload after the check cannot change what is verified.
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return artifacts.Content{}, "", err
	}
	if _, err := w.store.PutVerified(ctx, artifacts.VerifiedKey(a.OrgID, a.Sha256), f, a.SizeBytes); err != nil {
		return artifacts.Content{}, "", err
	}
	return content, "", nil
}

// expireWorker closes an upload intent that was never completed and removes its staged bytes.
type expireWorker struct {
	river.WorkerDefaults[artifacts.ExpireArgs]
	artifactJobs
}

func (w *expireWorker) Work(ctx context.Context, job *river.Job[artifacts.ExpireArgs]) error {
	org, id := job.Args.OrgID, job.Args.ArtifactID
	var expired bool
	err := inTenant(ctx, w.pool, org, func(q *workerstore.Queries) error {
		n, err := q.ExpireArtifact(ctx, workerstore.ExpireArtifactParams{OrgID: org, ID: id})
		if err != nil || n == 0 {
			return err
		}
		expired = true
		return q.InsertSystemAuditEvent(ctx, workerstore.InsertSystemAuditEventParams{
			OrgID: org, Action: "artifact.expire", Outcome: "success", RequestID: "job-" + strconv.FormatInt(job.ID, 10), ArtifactID: id,
		})
	})
	if err != nil {
		return fmt.Errorf("expire artifact: %w", err)
	}
	if expired {
		w.deleteStaged(ctx, org, id)
	}
	return nil
}

// deleteStaged removes staged bytes that are no longer needed. A failure is
// only logged: the object is unreachable to customers and lifecycle rules
// are the backstop.
func (j artifactJobs) deleteStaged(ctx context.Context, org, id uuid.UUID) {
	if err := j.store.DeleteStaged(ctx, artifacts.StagingKey(org, id)); err != nil {
		j.log.Warn("could not delete staged artifact", "artifact_id", id, "error", err)
	}
}
