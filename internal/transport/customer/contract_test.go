package customer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/sohantalukder/patchpilot/internal/contracttest"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/ratelimit"
)

// allowAll lets every request through; rate limiting has its own tests.
type allowAll struct{}

func (allowAll) Allow(context.Context, ratelimit.Rule, string) (ratelimit.Decision, error) {
	return ratelimit.Decision{Allowed: true}, nil
}

func TestContract(t *testing.T) {
	spec, err := GetSwagger()
	if err != nil {
		t.Fatal(err)
	}
	mount := func(r chi.Router, h httpx.Health) {
		Mount(r, Deps{Health: h, PublicOrigin: "http://127.0.0.1:3000", Limits: allowAll{}, Contact: ContactSetup{SiteOrigin: "https://www.example.test"}})
	}
	// The sign-in happy path needs Postgres and an IdP; it is covered by
	// tests/integration. Here the IdP-error callback checks the 400 problem shape.
	contracttest.Check(t, spec, mount, map[string]contracttest.Fixture{
		"GET /v1/auth/callback": func(base string) *http.Request {
			return httptest.NewRequest(http.MethodGet, base+"/v1/auth/callback?error=access_denied", nil)
		},
		// The form is off without a contact service: 503 problem; a bad link redirects.
		"POST /v1/contact": func(base string) *http.Request {
			req := httptest.NewRequest(http.MethodPost, base+"/v1/contact", strings.NewReader(`{}`))
			req.Header.Set("Content-Type", "application/json")
			return req
		},
		"GET /v1/contact/confirm": func(base string) *http.Request {
			return httptest.NewRequest(http.MethodGet, base+"/v1/contact/confirm?token=nope", nil)
		},
		// Without a token: 401 problem with WWW-Authenticate.
		"GET /v1/organizations/{orgId}": func(base string) *http.Request {
			return httptest.NewRequest(http.MethodGet, base+"/v1/organizations/0193f1c2-0000-7000-8000-000000000000", nil)
		},
	})
}
