package admin

import (
	"net/http"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
)

// StartLogin redirects the browser to the staff identity provider.
func (s server) StartLogin(w http.ResponseWriter, r *http.Request, p StartLoginParams) {
	mode := identity.LoginNormal
	if p.Reauth != nil && *p.Reauth {
		mode = identity.LoginReauth
	}
	s.web.StartLogin(w, r, p.ReturnTo, mode)
}

// CompleteLogin finishes staff sign-in and sets the session cookie.
func (s server) CompleteLogin(w http.ResponseWriter, r *http.Request, p CompleteLoginParams) {
	s.web.CompleteLogin(w, r, p.Code, p.State, p.Error)
}
