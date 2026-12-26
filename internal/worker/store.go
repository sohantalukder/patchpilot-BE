package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sohantalukder/patchpilot/internal/domain/storerelease"
	"github.com/sohantalukder/patchpilot/internal/platform/opslog"
	"github.com/sohantalukder/patchpilot/internal/platform/sealing"
	"github.com/sohantalukder/patchpilot/internal/store/workerstore"
	"github.com/sohantalukder/patchpilot/internal/storeapi/appstore"
	"github.com/sohantalukder/patchpilot/internal/storeapi/play"
)

// Store is what the worker needs for store jobs (ADR-0031). Without Keys
// (no STORE_CREDENTIAL_KEY) the store jobs aren't registered.
type Store struct {
	Keys *sealing.Sealer
	// Clients opens the store clients; tests point it at the fake stores.
	Clients storerelease.Clients
}

type storeJobs struct {
	pool  *pgxpool.Pool
	store Store
	log   *slog.Logger
}

// connection is a stored key, opened, with what the job needs to call its store.
type connection struct {
	workerstore.GetStoreConnectionForJobRow
	org   uuid.UUID
	plain []byte
}

// open loads a connection and opens its key. A key that won't open (the
// server's STORE_CREDENTIAL_KEY changed) is a store error, not a retry.
func (j storeJobs) open(ctx context.Context, orgID uuid.UUID, get func(q *workerstore.Queries) (workerstore.GetStoreConnectionForJobRow, error)) (connection, error) {
	c := connection{org: orgID}
	err := inTenant(ctx, j.pool, orgID, func(q *workerstore.Queries) error {
		var err error
		c.GetStoreConnectionForJobRow, err = get(q)
		return err
	})
	if err != nil {
		return c, err
	}
	if c.plain, err = j.store.Keys.Open(c.CredentialSealed, c.ID); err != nil {
		return c, fmt.Errorf("%w: the saved key can't be read on this server; connect it again", storerelease.ErrBadCredential)
	}
	return c, nil
}

// storeErrors are the store's own answers: retrying won't change them.
var storeErrors = []error{
	storerelease.ErrBadCredential, storerelease.ErrInvalidAction,
	play.ErrBadCredential, play.ErrAppNotFound, play.ErrPermission, play.ErrReviewInProgress, play.ErrEditConflict,
	play.ErrTrackNotFound, play.ErrInvalidRelease,
	appstore.ErrBadCredential, appstore.ErrPermission, appstore.ErrAppNotFound, appstore.ErrBetaGroupNotFound,
	appstore.ErrBuildNotFound, appstore.ErrProcessingFailed, appstore.ErrInvalid,
}

// final reports whether err is the store's answer rather than a hiccup.
func final(err error) bool {
	var api *appstore.APIError
	if errors.As(err, &api) && api.Status >= 400 && api.Status < 500 && api.Status != 429 {
		return true
	}
	for _, e := range storeErrors {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

// safeMessage is an error as the customer may read it: the store clients
// never put keys or tokens in errors, and anything secret-shaped is masked anyway.
func safeMessage(err error) string {
	return clip(opslog.Mask(printable(err.Error())), 300)
}

func optText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

// auditStore records a system action on a store row in the job's tenant transaction.
func auditStore(ctx context.Context, q *workerstore.Queries, jobID int64, orgID uuid.UUID, action, outcome, targetType string, target uuid.UUID) error {
	return q.InsertStoreAuditEvent(ctx, workerstore.InsertStoreAuditEventParams{OrgID: orgID, Action: action, Outcome: outcome,
		RequestID: "job-" + strconv.FormatInt(jobID, 10), TargetType: optText(targetType), TargetID: target})
}
