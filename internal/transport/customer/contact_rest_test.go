package customer

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/domain/contact"
	"github.com/sohantalukder/patchpilot/internal/platform/ratelimit"
	"github.com/sohantalukder/patchpilot/internal/transport/websession"
)

type fakeContact struct {
	got     []contact.Form
	ip      string
	confirm bool
}

func (f *fakeContact) Submit(_ context.Context, form contact.Form, ip string) error {
	f.got, f.ip = append(f.got, form), ip
	return nil
}

func (f *fakeContact) Confirm(_ context.Context, token string) (bool, error) {
	return f.confirm && token == "good", nil
}

// limitRules refuses the named rules, or fails when down.
type limitRules struct {
	refuse map[string]bool
	down   bool
}

func (l limitRules) Allow(_ context.Context, r ratelimit.Rule, _ string) (ratelimit.Decision, error) {
	if l.down {
		return ratelimit.Decision{}, ratelimit.ErrUnavailable
	}
	return ratelimit.Decision{Allowed: !l.refuse[r.Name]}, nil
}

const site = "https://www.example.test"

func contactServer(svc contactService, limits ratelimit.Checker) server {
	return server{
		web:      websession.Surface{Log: slog.New(slog.NewTextHandler(io.Discard, nil))},
		contact:  ContactSetup{Service: svc, SiteOrigin: site},
		limits:   limits,
		clientIP: func(*http.Request) string { return "203.0.113.9" },
	}
}

func postContact(s server, origin, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/contact", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	s.SubmitContactRequest(rec, req)
	return rec
}

const goodForm = `{"name":"Ada","email":"Ada@Example.COM","topic":"sales","message":"How much for 3 apps?","website":""}`

func TestSubmitContactRequest(t *testing.T) {
	accepted := `{"data":{"status":"check_email"}`
	for _, tc := range []struct {
		name, origin, body string
		limits             limitRules
		off                bool
		status             int
		stored             bool
	}{
		{name: "accepted from the site", origin: site, body: goodForm, status: 202, stored: true},
		{name: "accepted from a server (no origin)", body: goodForm, status: 202, stored: true},
		{name: "another origin", origin: "https://evil.example", body: goodForm, status: 403},
		{name: "honeypot", body: strings.Replace(goodForm, `"website":""`, `"website":"http://spam"`, 1), status: 202},
		{name: "unknown field", body: strings.Replace(goodForm, `"website"`, `"phone"`, 1), status: 400},
		{name: "trailing data", body: goodForm + `{}`, status: 400},
		{name: "over 16 KiB", body: `{"name":"` + strings.Repeat("a", 17<<10) + `"}`, status: 400},
		{name: "bad email", body: strings.Replace(goodForm, "Ada@Example.COM", "Ada <ada@example.com>", 1), status: 400},
		{name: "unknown topic", body: strings.Replace(goodForm, "sales", "jobs", 1), status: 400},
		{name: "message too long", body: strings.Replace(goodForm, "How much for 3 apps?", strings.Repeat("é", 5001), 1), status: 400},
		{name: "client over its limit", body: goodForm, limits: limitRules{refuse: map[string]bool{"contact_ip": true}}, status: 429},
		{name: "address over its limit looks accepted", body: goodForm, limits: limitRules{refuse: map[string]bool{"contact_email": true}}, status: 202},
		{name: "limiter down", body: goodForm, limits: limitRules{down: true}, status: 503},
		{name: "switched off", body: goodForm, off: true, status: 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeContact{}
			s := contactServer(svc, tc.limits)
			if tc.off {
				s.contact.Service = nil
			}
			rec := postContact(s, tc.origin, tc.body)
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.status, rec.Body)
			}
			if tc.status == 202 && !strings.HasPrefix(rec.Body.String(), accepted) {
				t.Errorf("body = %s, want the same accepted body every time", rec.Body)
			}
			if (len(svc.got) == 1) != tc.stored {
				t.Fatalf("stored %d requests, want stored=%v", len(svc.got), tc.stored)
			}
			if tc.stored && (svc.got[0].Email != "ada@example.com" || svc.ip != "203.0.113.9") {
				t.Errorf("stored %+v from %s; want a lowercased email and the client address", svc.got[0], svc.ip)
			}
		})
	}
}

func TestConfirmContactRequest(t *testing.T) {
	svc := &fakeContact{confirm: true}
	for _, tc := range []struct {
		name, query string
		svc         contactService
		want        string
	}{
		{"works", "?token=good", svc, site + "/contact/confirmed"},
		{"bad token", "?token=bad", svc, site + "/contact/confirmed?status=expired"},
		{"no token", "", svc, site + "/contact/confirmed?status=expired"},
		{"switched off", "?token=good", nil, site + "/contact/confirmed?status=expired"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := contactServer(tc.svc, limitRules{})
			req := httptest.NewRequest(http.MethodGet, "/v1/contact/confirm"+tc.query, nil)
			var p ConfirmContactRequestParams
			if tok := req.URL.Query().Get("token"); tok != "" {
				p.Token = &tok
			}
			rec := httptest.NewRecorder()
			s.ConfirmContactRequest(rec, req, p)
			if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != tc.want {
				t.Errorf("got %d to %q, want 303 to %q", rec.Code, rec.Header().Get("Location"), tc.want)
			}
		})
	}
}
