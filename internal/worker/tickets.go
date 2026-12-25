package worker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/riverqueue/river"

	"github.com/sohantalukder/patchpilot/internal/domain/tickets"
	"github.com/sohantalukder/patchpilot/internal/platform/objstore"
	"github.com/sohantalukder/patchpilot/internal/store/workerstore"
)

// attachmentWorker checks an uploaded ticket attachment (ADR-0023): exact
// size, declared SHA-256 and the file's own bytes for its type. It stores
// the bytes it hashed under tickets/ in the verified bucket, or rejects them.
type attachmentWorker struct {
	river.WorkerDefaults[tickets.CheckArgs]
	artifactJobs
}

func (w *attachmentWorker) Work(ctx context.Context, job *river.Job[tickets.CheckArgs]) error {
	org, id := job.Args.OrgID, job.Args.AttachmentID
	var a workerstore.GetTicketAttachmentForCheckRow
	err := inTenant(ctx, w.pool, org, func(q *workerstore.Queries) error {
		var err error
		a, err = q.GetTicketAttachmentForCheck(ctx, workerstore.GetTicketAttachmentForCheckParams{OrgID: org, ID: id})
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get attachment: %w", err)
	}
	if a.State != "pending" {
		return nil
	}
	reason, err := w.check(ctx, org, a)
	if err != nil {
		if job.Attempt < job.MaxAttempts {
			return err
		}
		w.log.Error("attachment check failed for good", "attachment_id", id, "error", err)
		reason = "could not be checked; attach it again"
	}
	err = inTenant(ctx, w.pool, org, func(q *workerstore.Queries) error {
		var n int64
		var err error
		action, outcome := "ticket.attachment_ready", "success"
		if reason != "" {
			action, outcome = "ticket.attachment_reject", "failure"
			n, err = q.MarkAttachmentRejected(ctx, workerstore.MarkAttachmentRejectedParams{OrgID: org, ID: id, RejectReason: pgtype.Text{String: reason, Valid: true}})
		} else {
			n, err = q.MarkAttachmentReady(ctx, workerstore.MarkAttachmentReadyParams{OrgID: org, ID: id})
		}
		if err != nil || n == 0 {
			return err
		}
		return q.InsertAttachmentAuditEvent(ctx, workerstore.InsertAttachmentAuditEventParams{
			OrgID: org, Action: action, Outcome: outcome, RequestID: "job-" + strconv.FormatInt(job.ID, 10), AttachmentID: id,
		})
	})
	if err != nil {
		return fmt.Errorf("record attachment check: %w", err)
	}
	if err := w.store.DeleteStaged(ctx, tickets.StagingKey(org, id)); err != nil {
		w.log.Warn("could not delete staged attachment", "attachment_id", id, "error", err)
	}
	return nil
}

// check returns a reason to reject (safe to show), or an error worth retrying.
// Attachments are at most 10 MiB, so they are checked in memory.
func (w *attachmentWorker) check(ctx context.Context, org uuid.UUID, a workerstore.GetTicketAttachmentForCheckRow) (string, error) {
	var buf bytes.Buffer
	n, err := w.store.ReadStaged(ctx, tickets.StagingKey(org, a.ID), &buf, a.SizeBytes)
	sum := sha256.Sum256(buf.Bytes())
	switch {
	case errors.Is(err, objstore.ErrNotFound):
		return "nothing was uploaded", nil
	case err != nil:
		return "", err
	case n != a.SizeBytes:
		return fmt.Sprintf("the upload is not %d bytes long", a.SizeBytes), nil
	case hex.EncodeToString(sum[:]) != a.Sha256:
		return "the upload does not match the declared SHA-256", nil
	}
	if err := tickets.Check(a.ContentType, bytes.NewReader(buf.Bytes())); errors.Is(err, tickets.ErrRejected) {
		return tickets.Reason(err), nil
	} else if err != nil {
		return "", err
	}
	if _, err := w.store.PutVerified(ctx, tickets.VerifiedKey(org, a.ID), bytes.NewReader(buf.Bytes()), a.SizeBytes); err != nil {
		return "", err
	}
	return "", nil
}
