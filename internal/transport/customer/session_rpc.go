package customer

import (
	"context"

	"connectrpc.com/connect"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
	"github.com/sohantalukder/patchpilot/internal/transport/websession"
)

// sessionRPC implements customer.v1.Session. The surface's
// Interceptor has already authenticated every call.
type sessionRPC struct {
	web websession.Surface
}

var _ customerv1connect.SessionHandler = sessionRPC{}

// GetMe returns the signed-in identity.
func (s sessionRPC) GetMe(ctx context.Context, _ *connect.Request[customerv1.GetMeRequest]) (*connect.Response[customerv1.GetMeResponse], error) {
	caller, err := websession.CallerFrom(ctx)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&customerv1.GetMeResponse{Data: &customerv1.GetMeData{IdentityId: caller.Identity.ID.String(),
		Email:       caller.Identity.Email,
		DisplayName: caller.Identity.DisplayName},
	}), nil
}

// Logout revokes the session and clears the cookie.
func (s sessionRPC) Logout(ctx context.Context, _ *connect.Request[customerv1.LogoutRequest]) (*connect.Response[customerv1.LogoutResponse], error) {
	res := connect.NewResponse(&customerv1.LogoutResponse{Data: &customerv1.LogoutData{}})
	if err := s.web.Logout(ctx, res.Header()); err != nil {
		return nil, err
	}
	return res, nil
}
