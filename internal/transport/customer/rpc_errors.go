package customer

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/billing"
	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
)

// rpcError maps domain errors to Connect codes. Domain error text is safe to
// show; anything else is logged and answered as a bare internal error.
func rpcError(ctx context.Context, log *slog.Logger, err error) error {
	code := connect.CodeInternal
	switch {
	case errors.Is(err, tenancy.ErrNotFound):
		code = connect.CodeNotFound
	case errors.Is(err, tenancy.ErrPermissionDenied):
		code = connect.CodePermissionDenied
	case errors.Is(err, tenancy.ErrInvalidArgument):
		code = connect.CodeInvalidArgument
	case errors.Is(err, tenancy.ErrAlreadyMember), errors.Is(err, tenancy.ErrAlreadyExists):
		code = connect.CodeAlreadyExists
	case errors.Is(err, tenancy.ErrFinalOwner), errors.Is(err, tenancy.ErrInvitationUnusable), errors.Is(err, tenancy.ErrEmailMismatch),
		errors.Is(err, tenancy.ErrStepUpRequired), errors.Is(err, tenancy.ErrNotConfigured), errors.Is(err, tenancy.ErrWebhooksOff),
		errors.Is(err, tenancy.ErrFrameworkLocked), errors.Is(err, tenancy.ErrReactNativeOnly), errors.Is(err, tenancy.ErrStoreKeysOff),
		errors.Is(err, tenancy.ErrNoStoreKey), errors.Is(err, tenancy.ErrSubscriptionActive):
		code = connect.CodeFailedPrecondition
	case errors.Is(err, tenancy.ErrConflict), errors.Is(err, tenancy.ErrNoRoot), errors.Is(err, tenancy.ErrQuotaExceeded):
		code = connect.CodeAborted // the resource's state changed or doesn't allow this now
	case errors.Is(err, billing.ErrUnavailable):
		// The cause names the payment provider and its setup; operators read it in the log, customers get the plain message.
		log.WarnContext(ctx, "billing unavailable", "error", err)
		return connect.NewError(connect.CodeUnavailable, billing.ErrUnavailable)
	}
	if code == connect.CodeInternal {
		log.ErrorContext(ctx, "rpc failed", "error", err)
		return connect.NewError(code, errors.New("internal error"))
	}
	return connect.NewError(code, err)
}

// parseID reads a UUID argument. A malformed ID is NotFound, like an unknown
// one, so probing reveals nothing.
func parseID(s string) (uuid.UUID, error) {
	id, err := uuid.Parse(s)
	if err != nil || len(s) != 36 {
		return uuid.Nil, connect.NewError(connect.CodeNotFound, tenancy.ErrNotFound)
	}
	return id, nil
}
