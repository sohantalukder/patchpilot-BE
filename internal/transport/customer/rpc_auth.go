package customer

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
)

type sessionKey struct{}

// signedIn is the authenticated caller of a session RPC.
type signedIn struct {
	identity identity.Identity
	token    string
}

// sessionInterceptor guards the session RPCs. It rejects calls whose Origin is
// not the customer app (CSRF defence together with the required Connect
// protocol header), then authenticates the session cookie.
func sessionInterceptor(auth *identity.Service, publicOrigin string, log *slog.Logger) connect.UnaryInterceptorFunc {
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if req.Header().Get("Origin") != publicOrigin {
				return nil, connect.NewError(connect.CodePermissionDenied, errors.New("request origin not allowed"))
			}
			token := sessionToken(req.Header())
			id, err := auth.Authenticate(ctx, token)
			if errors.Is(err, identity.ErrUnauthenticated) {
				return nil, connect.NewError(connect.CodeUnauthenticated, identity.ErrUnauthenticated)
			}
			if err != nil {
				log.ErrorContext(ctx, "session check failed", "error", err)
				return nil, connect.NewError(connect.CodeInternal, errors.New("internal error"))
			}
			return next(context.WithValue(ctx, sessionKey{}, signedIn{identity: id, token: token}), req)
		}
	}
}

func callerFrom(ctx context.Context) (signedIn, error) {
	s, ok := ctx.Value(sessionKey{}).(signedIn)
	if !ok {
		return signedIn{}, connect.NewError(connect.CodeUnauthenticated, identity.ErrUnauthenticated)
	}
	return s, nil
}
