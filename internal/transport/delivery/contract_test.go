package delivery

import (
	"net/http"
	"net/http/httptest"
	"strings"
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
	// Checks need Postgres and storage (tests/integration). Here a valid check
	// without a backend answers 503 temporarily_unavailable, which must match the contract.
	mount := func(r chi.Router, h httpx.Health) { Mount(r, Deps{Health: h}) }
	contracttest.Check(t, spec, mount, map[string]contracttest.Fixture{
		"POST /v1/check": func(base string) *http.Request {
			req := httptest.NewRequest(http.MethodPost, base+"/v1/check", strings.NewReader(`{"protocol":1,"organizationId":"0193f1c2-0000-7000-8000-000000000001",`+
				`"appId":"0193f1c2-0000-7000-8000-000000000002","platform":"android","runtimeId":"0193f1c2-0000-7000-8000-000000000003",`+
				`"channel":"production","installationId":"install-0001","generation":0,"rootVersion":1}`))
			req.Header.Set("Content-Type", "application/json")
			return req
		},
	})
}
