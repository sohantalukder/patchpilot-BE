package websession

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
)

// Profile reads the caller's name and username from the identity provider.
func (s Surface) Profile(ctx context.Context) (identity.Profile, error) {
	c, err := CallerFrom(ctx)
	if err != nil {
		return identity.Profile{}, err
	}
	p, err := s.Auth.Profile(ctx, c.token)
	return p, s.profileError(ctx, err)
}

// UpdateProfile changes the caller's name and username at the identity provider.
func (s Surface) UpdateProfile(ctx context.Context, p identity.Profile) error {
	c, err := CallerFrom(ctx)
	if err != nil {
		return err
	}
	return s.profileError(ctx, s.Auth.UpdateProfile(ctx, c.token, c.Identity.ID, p))
}

// profileError turns profile editing errors into answers the console can show.
func (s Surface) profileError(ctx context.Context, err error) error {
	var refused *identity.ProfileError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &refused):
		return connect.NewError(connect.CodeInvalidArgument, refused)
	case errors.Is(err, identity.ErrProviderSessionEnded):
		return connect.NewError(connect.CodeFailedPrecondition, identity.ErrProviderSessionEnded)
	case errors.Is(err, identity.ErrActionUnavailable):
		return connect.NewError(connect.CodeFailedPrecondition, identity.ErrActionUnavailable)
	case errors.Is(err, identity.ErrProviderUnavailable):
		s.Log.WarnContext(ctx, "profile: identity provider unavailable", "error", err)
		return connect.NewError(connect.CodeUnavailable, errors.New("your sign-in provider isn't answering; try again in a moment"))
	default:
		s.Log.ErrorContext(ctx, "profile failed", "error", err)
		return internalError()
	}
}
