package customer

import (
	"errors"
	"net/http"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

// StartLogin redirects the browser to the identity provider.
func (s server) StartLogin(w http.ResponseWriter, r *http.Request, p StartLoginParams) {
	returnTo := ""
	if p.ReturnTo != nil {
		returnTo = *p.ReturnTo
	}
	authURL, err := s.auth.StartLogin(r.Context(), returnTo)
	if err != nil {
		s.signInFailed(w, r, err)
		return
	}
	redirect(w, authURL)
}

// CompleteLogin finishes the redirect flow, sets the session cookie and
// sends the browser to the path it asked for at login.
func (s server) CompleteLogin(w http.ResponseWriter, r *http.Request, p CompleteLoginParams) {
	if p.Error != nil || p.Code == nil || p.State == nil {
		s.signInFailed(w, r, identity.ErrInvalidLogin)
		return
	}
	session, err := s.auth.CompleteLogin(r.Context(), *p.State, *p.Code)
	if err != nil {
		s.signInFailed(w, r, err)
		return
	}
	w.Header().Add("Set-Cookie", sessionCookie(session.Token, s.auth.SessionMaxAge()))
	redirect(w, session.ReturnTo)
}

// signInFailed maps sign-in errors to safe problem responses; causes are only logged.
func (s server) signInFailed(w http.ResponseWriter, r *http.Request, err error) {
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
