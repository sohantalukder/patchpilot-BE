package customer

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/sohantalukder/patchpilot/internal/domain/contact"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/opslog"
	"github.com/sohantalukder/patchpilot/internal/platform/ratelimit"
)

// ContactSetup is the public contact form (ADR-0033).
type ContactSetup struct {
	// Service stores requests; nil switches the form off (503).
	Service contactService
	// SiteOrigin is the public site: browser requests must carry it as
	// Origin, and confirmation links redirect to its /contact/confirmed.
	SiteOrigin string
}

type contactService interface {
	Submit(ctx context.Context, f contact.Form, clientIP string) error
	Confirm(ctx context.Context, token string) (bool, error)
}

// SubmitContactRequest stores a contact form as pending. Accepted, honeypot
// and over-the-address-limit requests all get the same 202.
func (s server) SubmitContactRequest(w http.ResponseWriter, r *http.Request) {
	opslog.OmitRequestBody(r.Context()) // names, emails and messages stay out of the request log (ADR-0033 §11)
	c := s.contact
	if c.Service == nil {
		httpx.WriteProblem(w, r, http.StatusServiceUnavailable, "unavailable", "The contact form is switched off on this server.")
		return
	}
	if o := r.Header.Get("Origin"); o != "" && o != c.SiteOrigin {
		httpx.WriteProblem(w, r, http.StatusForbidden, "origin_not_allowed", "The contact form accepts requests from the PatchPilot site only.")
		return
	}
	if !s.allow(w, r, contact.IPLimit, s.clientIP(r), true) {
		return
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, contact.MaxBody))
	dec.DisallowUnknownFields()
	var f contact.Form
	err := dec.Decode(&f)
	if err == nil && dec.Decode(new(json.RawMessage)) != io.EOF {
		err = errors.New("trailing data")
	}
	if err != nil {
		detail := "The form isn't valid JSON for this endpoint."
		if mbe := new(http.MaxBytesError); errors.As(err, &mbe) {
			detail = "The form is over 16 KiB."
		}
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", detail)
		return
	}
	if f.IsBot() {
		s.web.Log.WarnContext(r.Context(), "contact form honeypot filled", "event", "security.contact_honeypot")
		contactAccepted(w, r)
		return
	}
	if f, err = f.Clean(); err != nil {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", strings.TrimPrefix(err.Error(), contact.ErrInvalid.Error()+": "))
		return
	}
	if !s.allow(w, r, contact.EmailLimit, contact.EmailKey(f.Email), false) {
		return
	}
	if err := c.Service.Submit(r.Context(), f, s.clientIP(r)); err != nil {
		s.web.Log.ErrorContext(r.Context(), "contact request not stored", "error", err)
		httpx.WriteProblem(w, r, http.StatusInternalServerError, "internal", "The form could not be sent. Try again in a few minutes.")
		return
	}
	contactAccepted(w, r)
}

// allow counts one request under rule. When it refuses, it has answered
// 429 when tell, otherwise the usual 202; a limiter that is down gets 503.
func (s server) allow(w http.ResponseWriter, r *http.Request, rule ratelimit.Rule, key string, tell bool) bool {
	d, err := s.limits.Allow(r.Context(), rule, key)
	if err != nil {
		s.web.Log.ErrorContext(r.Context(), "rate limiter unavailable; refusing", "rule", rule.Name, "error", err)
		w.Header().Set("Retry-After", "5")
		httpx.WriteProblem(w, r, http.StatusServiceUnavailable, "unavailable", "Temporarily unavailable. Retry later.")
		return false
	}
	if !d.Allowed {
		s.web.Log.WarnContext(r.Context(), "rate limit exceeded", "event", "security.rate_limited", "rule", rule.Name)
		if tell {
			w.Header().Set("Retry-After", ratelimit.Seconds(d))
			httpx.WriteProblem(w, r, http.StatusTooManyRequests, "rate_limited", "Too many requests. Retry later.")
		} else {
			contactAccepted(w, r)
		}
	}
	return d.Allowed
}

func contactAccepted(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, r, http.StatusAccepted, ContactAccepted{Status: CheckEmail})
}

// ConfirmContactRequest confirms a request from its email link and sends the
// browser to the public site's result page.
func (s server) ConfirmContactRequest(w http.ResponseWriter, r *http.Request, params ConfirmContactRequestParams) {
	c := s.contact
	target := c.SiteOrigin + "/contact/confirmed"
	ok := false
	if c.Service != nil && params.Token != nil {
		var err error
		if ok, err = c.Service.Confirm(r.Context(), *params.Token); err != nil {
			s.web.Log.ErrorContext(r.Context(), "contact confirmation failed", "error", err)
		}
	}
	if !ok {
		target += "?status=expired"
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Location", target)
	w.WriteHeader(http.StatusSeeOther)
}
