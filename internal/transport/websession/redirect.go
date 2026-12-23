package websession

import (
	"errors"
	"net/http"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

// StartLogin redirects the browser to the identity provider. reauth (staff
// step-up) makes the IdP authenticate again even with a live IdP session.
func (s Surface) StartLogin(w http.ResponseWriter, r *http.Request, returnTo *string, reauth bool) {
	authURL, err := s.Auth.StartLogin(r.Context(), deref(returnTo), reauth)
	if err != nil {
		s.signInFailed(w, r, err)
		return
	}
	redirect(w, authURL)
}

// CompleteLogin finishes the redirect flow, sets the session cookie and sends
// the browser to the path it asked for at login. idpError is the IdP's error
// parameter; any value fails the sign-in.
func (s Surface) CompleteLogin(w http.ResponseWriter, r *http.Request, code, state, idpError *string) {
	if idpError != nil || code == nil || state == nil {
		s.signInFailed(w, r, identity.ErrInvalidLogin)
		return
	}
	session, err := s.Auth.CompleteLogin(r.Context(), *state, *code)
	if err != nil {
		s.signInFailed(w, r, err)
		return
	}
	w.Header().Add("Set-Cookie", s.Cookie.Issue(session.Token, s.Auth.SessionMaxAge()))
	redirect(w, session.ReturnTo)
}

// signInFailed maps sign-in errors to safe problem responses; causes are only logged.
func (s Surface) signInFailed(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, identity.ErrProviderUnavailable):
		s.Log.WarnContext(r.Context(), "sign-in unavailable", "error", err)
		httpx.WriteProblem(w, r, http.StatusServiceUnavailable, "sign_in_unavailable", identity.ErrProviderUnavailable.Error())
	case errors.Is(err, identity.ErrInvalidLogin):
		s.Log.InfoContext(r.Context(), "sign-in rejected", "error", err)
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_login", identity.ErrInvalidLogin.Error())
	default:
		s.Log.ErrorContext(r.Context(), "sign-in failed", "error", err)
		httpx.WriteProblem(w, r, http.StatusInternalServerError, "internal", "")
	}
}

// redirect answers 302 without a body, so the response matches the contract.
func redirect(w http.ResponseWriter, location string) {
	w.Header().Set("Location", location)
	w.WriteHeader(http.StatusFound)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
