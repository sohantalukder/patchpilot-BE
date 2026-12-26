package customer

import (
	"net/http"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

// StartLogin redirects the browser to the customer identity provider.
func (s server) StartLogin(w http.ResponseWriter, r *http.Request, p StartLoginParams) {
	if p.Account != nil && !p.Account.Valid() {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_request", "account must be profile, email or password")
		return
	}
	mode := identity.LoginNormal
	switch {
	case p.Account != nil:
		mode = map[StartLoginParamsAccount]identity.LoginMode{
			Profile: identity.LoginEditProfile, Email: identity.LoginChangeEmail, Password: identity.LoginChangePassword,
		}[*p.Account]
	case p.Signup != nil && *p.Signup:
		mode = identity.LoginSignUp
	case p.TwoFactorSetup != nil && *p.TwoFactorSetup:
		mode = identity.LoginTwoFactorSetup
	case p.Reauth != nil && *p.Reauth:
		mode = identity.LoginReauth
	}
	s.web.StartLogin(w, r, p.ReturnTo, mode)
}

// CompleteLogin finishes customer sign-in and sets the session cookie.
func (s server) CompleteLogin(w http.ResponseWriter, r *http.Request, p CompleteLoginParams) {
	s.web.CompleteLogin(w, r, p.Code, p.State, p.Error)
}

// BackchannelLogout ends every session of the person named in the IdP's logout token.
func (s server) BackchannelLogout(w http.ResponseWriter, r *http.Request) {
	s.web.BackchannelLogout(w, r)
}

// GetEmailCode describes the sign-in waiting for its emailed code.
func (s server) GetEmailCode(w http.ResponseWriter, r *http.Request) { s.web.EmailCodeStatus(w, r) }

// VerifyEmailCode finishes signing in with the emailed code.
func (s server) VerifyEmailCode(w http.ResponseWriter, r *http.Request) { s.web.VerifyEmailCode(w, r) }

// ResendEmailCode emails a new sign-in code.
func (s server) ResendEmailCode(w http.ResponseWriter, r *http.Request) { s.web.ResendEmailCode(w, r) }
