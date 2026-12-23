package customer

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/patchpilot/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/patchpilot/customer/v1/customerv1connect"
)

// sessionRPC implements patchpilot.customer.v1.SessionService. sessionInterceptor
// has already authenticated every call.
type sessionRPC struct {
	auth *identity.Service
}

var _ customerv1connect.SessionServiceHandler = sessionRPC{}

// GetMe returns the signed-in identity.
func (s sessionRPC) GetMe(ctx context.Context, _ *connect.Request[customerv1.GetMeRequest]) (*connect.Response[customerv1.GetMeResponse], error) {
	caller, err := callerFrom(ctx)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&customerv1.GetMeResponse{
		IdentityId:  caller.identity.ID.String(),
		Email:       caller.identity.Email,
		DisplayName: caller.identity.DisplayName,
	}), nil
}

// Logout revokes the session and clears the cookie.
func (s sessionRPC) Logout(ctx context.Context, _ *connect.Request[customerv1.LogoutRequest]) (*connect.Response[customerv1.LogoutResponse], error) {
	caller, err := callerFrom(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.auth.Logout(ctx, caller.token); err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("internal error"))
	}
	res := connect.NewResponse(&customerv1.LogoutResponse{})
	res.Header().Add("Set-Cookie", sessionCookie("", 0))
	return res, nil
}
