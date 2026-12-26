package websession

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

// VerifyPath is the app page where a waiting sign-in enters its emailed code.
const VerifyPath = "/sign-in/verify"

// pendingCookie names a sign-in waiting for its email code (15 minutes, Lax:
// it is set on the IdP's cross-site redirect back).
func (s Surface) pendingCookie() Cookie {
	return Cookie{Name: s.Cookie.Name + "_pending", SameSite: http.SameSiteLaxMode, plain: s.Cookie.plain}
}

// pendingRedirect sends a waiting sign-in to the code page.
func (s Surface) pendingRedirect(w http.ResponseWriter, session identity.Session) {
	w.Header().Add("Set-Cookie", s.pendingCookie().Issue(session.Token, s.Auth.PendingMaxAge()))
	redirect(w, VerifyPath+"?returnTo="+url.QueryEscape(session.ReturnTo))
}

// EmailCodeStatus says where the code went and when another may be sent.
func (s Surface) EmailCodeStatus(w http.ResponseWriter, r *http.Request) {
	token := s.pendingCookie().Read(r.Header)
	if token == "" {
		s.codeFailed(w, r, identity.ErrPendingGone, 0)
		return
	}
	info, err := s.Auth.PendingEmailCode(r.Context(), token)
	if err != nil {
		s.codeFailed(w, r, err, 0)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"email": info.Email, "codeExpireTime": info.CodeExpires.UTC().Format(time.RFC3339), "resendTime": info.ResendAt.UTC().Format(time.RFC3339),
		"resendsLeft": info.ResendsLeft, "attemptsLeft": info.AttemptsLeft,
	})
}

// VerifyEmailCode finishes a waiting sign-in with the emailed code.
func (s Surface) VerifyEmailCode(w http.ResponseWriter, r *http.Request) {
	if !s.sameOrigin(w, r) {
		return
	}
	var body struct {
		Code string `json:"code"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil || len(body.Code) != 6 {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_code", "Enter the 6-digit code from the email.")
		return
	}
	session, left, err := s.Auth.VerifyEmailCode(r.Context(), s.pendingCookie().Read(r.Header), body.Code)
	if err != nil {
		s.codeFailed(w, r, err, left)
		return
	}
	w.Header().Add("Set-Cookie", s.pendingCookie().Clear())
	w.Header().Add("Set-Cookie", s.Cookie.Issue(session.Token, s.Auth.SessionMaxAge()))
	writeJSON(w, http.StatusOK, map[string]string{"returnTo": session.ReturnTo})
}

// ResendEmailCode emails a new code for a waiting sign-in.
func (s Surface) ResendEmailCode(w http.ResponseWriter, r *http.Request) {
	if !s.sameOrigin(w, r) {
		return
	}
	if err := s.Auth.ResendEmailCode(r.Context(), s.pendingCookie().Read(r.Header)); err != nil {
		s.codeFailed(w, r, err, 0)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s Surface) sameOrigin(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("Origin") == s.Origin {
		return true
	}
	httpx.WriteProblem(w, r, http.StatusForbidden, "origin_refused", "request origin not allowed")
	return false
}

func (s Surface) codeFailed(w http.ResponseWriter, r *http.Request, err error, left int) {
	switch {
	case errors.Is(err, identity.ErrPendingGone):
		w.Header().Add("Set-Cookie", s.pendingCookie().Clear())
		httpx.WriteProblem(w, r, http.StatusUnauthorized, "sign_in_again", identity.ErrPendingGone.Error())
	case errors.Is(err, identity.ErrCodeWrong):
		detail := fmt.Sprintf("That code isn't right. %d tries left.", left)
		if left == 1 {
			detail = "That code isn't right. 1 try left."
		}
		if left <= 0 {
			w.Header().Add("Set-Cookie", s.pendingCookie().Clear())
			httpx.WriteProblem(w, r, http.StatusUnauthorized, "sign_in_again", "That code isn't right, and there are no tries left. Sign in again.")
			return
		}
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_code", detail)
	case errors.Is(err, identity.ErrCodeExpired):
		httpx.WriteProblem(w, r, http.StatusBadRequest, "code_expired", identity.ErrCodeExpired.Error())
	case errors.Is(err, identity.ErrResendTooSoon):
		httpx.WriteProblem(w, r, http.StatusTooManyRequests, "resend_too_soon", identity.ErrResendTooSoon.Error())
	case errors.Is(err, identity.ErrCodeNotSent):
		s.Log.WarnContext(r.Context(), "sign-in code not sent", "error", err)
		httpx.WriteProblem(w, r, http.StatusServiceUnavailable, "code_not_sent", identity.ErrCodeNotSent.Error())
	default:
		s.Log.ErrorContext(r.Context(), "email code failed", "error", err)
		httpx.WriteProblem(w, r, http.StatusInternalServerError, "internal", "")
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
