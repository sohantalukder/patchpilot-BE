package websession

import (
	"errors"
	"net/http"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

// StartLogin redirects the browser to the identity provider for mode.
func (s Surface) StartLogin(w http.ResponseWriter, r *http.Request, returnTo *string, mode identity.LoginMode) {
	authURL, state, err := s.Auth.StartLogin(r.Context(), deref(returnTo), mode)
	if err != nil {
		s.SignInProblem(w, r, err)
		return
	}
	w.Header().Add("Set-Cookie", s.loginCookie().Issue(state, s.Auth.LoginFlowMaxAge()))
	redirect(w, authURL)
}

// CompleteLogin finishes the redirect flow, sets the session cookie and sends
// the browser to the path it asked for at login. idpError is the IdP's error
// parameter; any value fails the sign-in. The state must match the login
// cookie set by StartLogin, so a callback URL started in another browser can't
// sign this one in (login CSRF). A session the browser already held is ended.
func (s Surface) CompleteLogin(w http.ResponseWriter, r *http.Request, code, state, idpError *string) {
	login := s.loginCookie()
	bound := login.Read(r.Header)
	if bound != "" {
		w.Header().Add("Set-Cookie", login.Clear())
	}
	if idpError != nil {
		s.Log.InfoContext(r.Context(), "sign-in cancelled or refused at the identity provider", "idp_error", clip(*idpError, 64))
		redirect(w, problemPath("cancelled"))
		return
	}
	if code == nil || state == nil {
		s.SignInProblem(w, r, identity.ErrInvalidLogin)
		return
	}
	session, err := s.Auth.CompleteLogin(r.Context(), identity.Callback{
		State: *state, Code: *code, BoundState: bound, Previous: s.Cookie.Read(r.Header),
	})
	if err != nil {
		s.SignInProblem(w, r, err)
		return
	}
	if session.Pending {
		s.pendingRedirect(w, session)
		return
	}
	w.Header().Add("Set-Cookie", s.Cookie.Issue(session.Token, s.Auth.SessionMaxAge()))
	redirect(w, session.ReturnTo)
}

// BackchannelLogout serves OIDC back-channel logout: a form POST from the IdP
// with one logout_token. The answer is never cached.
func (s Surface) BackchannelLogout(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var token string
	if err := r.ParseForm(); err == nil && len(r.PostForm["logout_token"]) == 1 {
		token = r.PostForm.Get("logout_token")
	}
	err := s.Auth.BackchannelLogout(r.Context(), token)
	switch {
	case err == nil:
		w.WriteHeader(http.StatusOK)
	case errors.Is(err, identity.ErrInvalidLogout):
		s.Log.WarnContext(r.Context(), "back-channel logout rejected", "error", err)
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_logout_token", identity.ErrInvalidLogout.Error())
	default:
		s.signInFailed(w, r, err)
	}
}

// signInFailed maps errors to safe problem responses for machine callers
// (back-channel logout); causes are only logged.
func (s Surface) signInFailed(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, identity.ErrProviderUnavailable):
		s.Log.WarnContext(r.Context(), "sign-in unavailable", "error", err)
		httpx.WriteProblem(w, r, http.StatusServiceUnavailable, "sign_in_unavailable", identity.ErrProviderUnavailable.Error())
	case errors.Is(err, identity.ErrActionUnavailable):
		httpx.WriteProblem(w, r, http.StatusBadRequest, "action_unavailable", identity.ErrActionUnavailable.Error())
	case errors.Is(err, identity.ErrNoVerifiedEmail):
		httpx.WriteProblem(w, r, http.StatusBadRequest, "email_not_verified", identity.ErrNoVerifiedEmail.Error())
	case errors.Is(err, identity.ErrInvalidLogin):
		s.Log.InfoContext(r.Context(), "sign-in rejected", "error", err)
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_login", identity.ErrInvalidLogin.Error())
	default:
		s.Log.ErrorContext(r.Context(), "sign-in failed", "error", err)
		httpx.WriteProblem(w, r, http.StatusInternalServerError, "internal", "")
	}
}

// SignInProblem sends the browser to the console's sign-in problem page
// (/sign-in/problem?reason=...), which explains what happened and offers a
// fresh sign-in. The login and callback endpoints are page loads, so they never
// answer a person with a problem document. Causes are only logged.
func (s Surface) SignInProblem(w http.ResponseWriter, r *http.Request, err error) {
	reason := "expired"
	switch {
	case errors.Is(err, identity.ErrProviderUnavailable):
		s.Log.WarnContext(r.Context(), "sign-in unavailable", "error", err)
		reason = "unavailable"
	case errors.Is(err, identity.ErrActionUnavailable):
		reason = "action_unavailable"
	case errors.Is(err, identity.ErrNoVerifiedEmail):
		reason = "email_not_verified"
	case errors.Is(err, identity.ErrInvalidLogin):
		s.Log.InfoContext(r.Context(), "sign-in rejected", "error", err)
	default:
		s.Log.ErrorContext(r.Context(), "sign-in failed", "error", err)
		reason = "internal"
	}
	redirect(w, problemPath(reason))
}

func problemPath(reason string) string { return "/sign-in/problem?reason=" + reason }

func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// redirect answers 302 without a body, so the response matches the contract.
func redirect(w http.ResponseWriter, location string) {
	w.Header().Set("Location", location)
	w.WriteHeader(http.StatusFound)
}

// loginCookie holds the pending state between StartLogin and the callback. It
// is Lax for both surfaces: the IdP's redirect back is a cross-site top-level
// navigation, which never carries a Strict cookie.
func (s Surface) loginCookie() Cookie {
	return Cookie{Name: s.Cookie.Name + "_login", SameSite: http.SameSiteLaxMode, plain: s.Cookie.plain}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
