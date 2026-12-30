package ingest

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
	// Storing needs Postgres (tests/integration). Here a valid call without a
	// backend answers 503 temporarily_unavailable, which must match the contract.
	mount := func(r chi.Router, h httpx.Health) { Mount(r, Deps{Health: h}) }
	post := func(path, body string) contracttest.Fixture {
		return func(base string) *http.Request {
			req := httptest.NewRequest(http.MethodPost, base+path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			return req
		}
	}
	contracttest.Check(t, spec, mount, map[string]contracttest.Fixture{
		"POST /v1/monitor/config": post("/v1/monitor/config", `{"protocol":1,"organizationId":"0193f1c2-0000-7000-8000-000000000001",`+
			`"appId":"0193f1c2-0000-7000-8000-000000000002","platform":"ios","installationId":"install-0001","sdk":{"name":"flutter","version":"0.1.0"}}`),
		"POST /v1/monitor/records": post("/v1/monitor/records", `{"protocol":1,"batchId":"0193f1c2-ffff-7000-8000-000000000000",`+
			`"organizationId":"0193f1c2-0000-7000-8000-000000000001","appId":"0193f1c2-0000-7000-8000-000000000002","platform":"android",`+
			`"installationId":"install-0001","sdk":{"name":"react-native","version":"0.1.0"},"sentAt":1798675200000,`+
			`"sessions":[{"id":"0193f1c2-0000-7000-8000-0000000000aa","startedAt":1798675100000,"foreground":true,"code":{"appVersion":"1","appBuild":"1"}}],`+
			`"records":[{"id":"0193f1c2-0001-7000-8000-000000000000","kind":"log","time":1798675150000,"session":0,"severity":"info","body":"hi"}]}`),
	})
}
