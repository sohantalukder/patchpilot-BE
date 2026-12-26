package metrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

func TestMiddlewareLabelsByRoutePatternNotPath(t *testing.T) {
	m := New("test-api")
	r := chi.NewRouter()
	r.Use(m.Middleware)
	r.Get("/v1/apps/{appID}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	for _, p := range []string{"/v1/apps/a1", "/v1/apps/a2", "/random/scan/1", "/random/scan/2"} {
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, p, nil))
	}
	want := `
# HELP patchpilot_http_requests_total HTTP requests by route pattern, method and status class.
# TYPE patchpilot_http_requests_total counter
patchpilot_http_requests_total{code="4xx",method="GET",route="/v1/apps/{appID}",service="test-api"} 2
patchpilot_http_requests_total{code="4xx",method="GET",route="unmatched",service="test-api"} 2
`
	if err := testutil.GatherAndCompare(m.Registry, strings.NewReader(want), "patchpilot_http_requests_total"); err != nil {
		t.Fatal(err)
	}
}

func TestOddMethodsShareOneLabel(t *testing.T) {
	m := New("test-api")
	h := m.Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("BREW", "/", nil))
	if n := testutil.ToFloat64(m.requests.WithLabelValues("unmatched", "other", "2xx")); n != 1 {
		t.Fatalf("other-method requests = %v, want 1", n)
	}
}
