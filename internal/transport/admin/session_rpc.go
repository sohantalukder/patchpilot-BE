package admin

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	"github.com/sohantalukder/patchpilot/internal/domain/staffroles"
	adminv1 "github.com/sohantalukder/patchpilot/internal/gen/admin/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/admin/v1/adminv1connect"
	"github.com/sohantalukder/patchpilot/internal/transport/websession"
)

// sessionRPC implements admin.v1.Session. The surface's
// Interceptor has already authenticated every call.
type sessionRPC struct {
	web   websession.Surface
	roles *staffroles.Service
}

var _ adminv1connect.SessionHandler = sessionRPC{}

// GetMe returns the signed-in staff identity.
func (s sessionRPC) GetMe(ctx context.Context, _ *connect.Request[adminv1.GetMeRequest]) (*connect.Response[adminv1.GetMeResponse], error) {
	caller, err := websession.CallerFrom(ctx)
	if err != nil {
		return nil, err
	}
	roles, err := s.roles.Roles(ctx, caller.Identity.ID)
	if err != nil {
		s.web.Log.ErrorContext(ctx, "load staff roles", "error", err)
		return nil, connect.NewError(connect.CodeInternal, errors.New("internal error"))
	}
	return connect.NewResponse(&adminv1.GetMeResponse{Data: &adminv1.GetMeData{IdentityId: caller.Identity.ID.String(),
		Email:       caller.Identity.Email,
		DisplayName: caller.Identity.DisplayName,
		Roles:       rolesToProto(roles)},
	}), nil
}

// Logout revokes the session and clears the cookie.
func (s sessionRPC) Logout(ctx context.Context, _ *connect.Request[adminv1.LogoutRequest]) (*connect.Response[adminv1.LogoutResponse], error) {
	res := connect.NewResponse(&adminv1.LogoutResponse{Data: &adminv1.LogoutData{}})
	if err := s.web.Logout(ctx, res.Header()); err != nil {
		return nil, err
	}
	return res, nil
}

// LogoutEverywhere ends every session of the caller and clears the cookie.
func (s sessionRPC) LogoutEverywhere(ctx context.Context, _ *connect.Request[adminv1.LogoutEverywhereRequest]) (*connect.Response[adminv1.LogoutEverywhereResponse], error) {
	res := connect.NewResponse(&adminv1.LogoutEverywhereResponse{Data: &adminv1.LogoutEverywhereData{}})
	if err := s.web.LogoutEverywhere(ctx, res.Header()); err != nil {
		return nil, err
	}
	return res, nil
}
