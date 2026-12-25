package websession

import (
	"github.com/sohantalukder/patchpilot/internal/platform/opslog"

	"context"
	"errors"
	"net/http"

	"connectrpc.com/connect"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
)

type callerKey struct{}

// Caller is the authenticated caller of a session RPC.
type Caller struct {
	Identity identity.Identity
	token    string
}

// Interceptor guards session RPCs. It rejects calls whose Origin is not the
// dashboard (CSRF defence together with the required Connect protocol header
// and the cookie's SameSite), then authenticates the surface's session cookie.
func (s Surface) Interceptor() connect.UnaryInterceptorFunc {
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if req.Header().Get("Origin") != s.Origin {
				return nil, connect.NewError(connect.CodePermissionDenied, errors.New("request origin not allowed"))
			}
			token := s.Cookie.Read(req.Header())
			id, err := s.Auth.Authenticate(ctx, token)
			if errors.Is(err, identity.ErrUnauthenticated) {
				return nil, connect.NewError(connect.CodeUnauthenticated, identity.ErrUnauthenticated)
			}
			if err != nil {
				s.Log.ErrorContext(ctx, "session check failed", "error", err)
				return nil, internalError()
			}
			opslog.SetActor(ctx, "identity", id.ID)
			return next(context.WithValue(ctx, callerKey{}, Caller{Identity: id, token: token}), req)
		}
	}
}

// CallerFrom returns the caller the Interceptor authenticated.
func CallerFrom(ctx context.Context) (Caller, error) {
	c, ok := ctx.Value(callerKey{}).(Caller)
	if !ok {
		return Caller{}, connect.NewError(connect.CodeUnauthenticated, identity.ErrUnauthenticated)
	}
	return c, nil
}

// Logout revokes the caller's session and sets the header that clears its cookie.
func (s Surface) Logout(ctx context.Context, h http.Header) error {
	c, err := CallerFrom(ctx)
	if err != nil {
		return err
	}
	if err := s.Auth.Logout(ctx, c.token, c.Identity.ID); err != nil {
		s.Log.ErrorContext(ctx, "logout failed", "error", err)
		return internalError()
	}
	h.Set("Set-Cookie", s.Cookie.Clear())
	return nil
}

func internalError() error {
	return connect.NewError(connect.CodeInternal, errors.New("internal error"))
}
