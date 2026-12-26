package customer

import (
	"net/http"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
)

// StartLogin redirects the browser to the customer identity provider.
func (s server) StartLogin(w http.ResponseWriter, r *http.Request, p StartLoginParams) {
	mode := identity.LoginNormal
	switch {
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
