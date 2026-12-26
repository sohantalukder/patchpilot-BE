package customer

import (
	"context"

	"connectrpc.com/connect"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
	"github.com/sohantalukder/patchpilot/internal/transport/websession"
)

// sessionRPC implements customer.v1.Session. The surface's
// Interceptor has already authenticated every call.
type sessionRPC struct {
	web       websession.Surface
	twoFactor TwoFactorOptions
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
		DisplayName: caller.Identity.DisplayName,
		TwoFactor: &customerv1.TwoFactor{
			Enabled: caller.Identity.TwoFactor, SetupAvailable: s.twoFactor.SetupAvailable,
			ManageUrl: s.twoFactor.ManageURL, RequiredForStepUp: s.twoFactor.RequiredForStepUp,
		},
		Username: caller.Identity.Username,
		Account: &customerv1.AccountOptions{EditProfile: s.twoFactor.EditProfile, ChangeEmail: s.twoFactor.ChangeEmail, ChangePassword: s.twoFactor.ChangePassword,
			EditProfileInline: s.web.Auth.ProfileEditingOn()},
		SignInCode: &customerv1.SignInCode{Available: s.web.Auth.EmailCodesRequired(), On: !caller.Identity.EmailCodeOff},
	},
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

// LogoutEverywhere ends every session of the caller and clears the cookie.
func (s sessionRPC) LogoutEverywhere(ctx context.Context, _ *connect.Request[customerv1.LogoutEverywhereRequest]) (*connect.Response[customerv1.LogoutEverywhereResponse], error) {
	res := connect.NewResponse(&customerv1.LogoutEverywhereResponse{Data: &customerv1.LogoutEverywhereData{}})
	if err := s.web.LogoutEverywhere(ctx, res.Header()); err != nil {
		return nil, err
	}
	return res, nil
}

// GetProfile reads the caller's name and username from the identity provider.
func (s sessionRPC) GetProfile(ctx context.Context, _ *connect.Request[customerv1.GetProfileRequest]) (*connect.Response[customerv1.GetProfileResponse], error) {
	p, err := s.web.Profile(ctx)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&customerv1.GetProfileResponse{Data: profileOut(p)}), nil
}

// UpdateProfile changes the caller's name and username at the identity provider.
func (s sessionRPC) UpdateProfile(ctx context.Context, req *connect.Request[customerv1.UpdateProfileRequest]) (*connect.Response[customerv1.UpdateProfileResponse], error) {
	in := req.Msg.GetProfile()
	p := identity.Profile{FirstName: in.GetFirstName(), LastName: in.GetLastName(), Username: in.GetUsername()}
	if err := s.web.UpdateProfile(ctx, p); err != nil {
		return nil, err
	}
	saved, err := s.web.Profile(ctx)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&customerv1.UpdateProfileResponse{Data: profileOut(saved)}), nil
}

func profileOut(p identity.Profile) *customerv1.Profile {
	return &customerv1.Profile{FirstName: p.FirstName, LastName: p.LastName, Username: p.Username}
}

// SetSignInCode turns the caller's emailed sign-in code on or off.
func (s sessionRPC) SetSignInCode(ctx context.Context, req *connect.Request[customerv1.SetSignInCodeRequest]) (*connect.Response[customerv1.SetSignInCodeResponse], error) {
	if err := s.web.SetEmailCode(ctx, req.Msg.GetOn()); err != nil {
		return nil, err
	}
	return connect.NewResponse(&customerv1.SetSignInCodeResponse{Data: &customerv1.SetSignInCodeData{}}), nil
}
