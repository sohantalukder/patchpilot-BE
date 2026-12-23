package customer

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/sohantalukder/patchpilot/internal/contracttest"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

func TestContract(t *testing.T) {
	spec, err := GetSwagger()
	if err != nil {
		t.Fatal(err)
	}
	mount := func(r chi.Router, h httpx.Health) {
		Mount(r, Deps{Health: h, PublicOrigin: "http://127.0.0.1:3000"})
	}
	// The sign-in happy path needs Postgres and an IdP; it is covered by
	// tests/integration. Here the IdP-error callback checks the 400 problem shape.
	contracttest.Check(t, spec, mount, map[string]contracttest.Fixture{
		"GET /v1/auth/callback": func(base string) *http.Request {
			return httptest.NewRequest(http.MethodGet, base+"/v1/auth/callback?error=access_denied", nil)
		},
	})
}
