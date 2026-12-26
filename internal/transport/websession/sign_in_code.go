package websession

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
)

// SetEmailCode turns the caller's emailed sign-in code on or off.
func (s Surface) SetEmailCode(ctx context.Context, on bool) error {
	c, err := CallerFrom(ctx)
	if err != nil {
		return err
	}
	switch err := s.Auth.SetEmailCode(ctx, c.Identity, on); {
	case err == nil:
		return nil
	case errors.Is(err, identity.ErrCodesOff), errors.Is(err, identity.ErrRecentSignIn):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	default:
		s.Log.ErrorContext(ctx, "set sign-in code failed", "error", err)
		return internalError()
	}
}
