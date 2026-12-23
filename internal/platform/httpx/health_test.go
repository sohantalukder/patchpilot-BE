package httpx

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLiveness(t *testing.T) {
	var logs bytes.Buffer
	rec := serve(newTestRouter(t, stubPinger{}, &logs), httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"status":"ok"}` {
		t.Fatalf("healthz = %d %s", rec.Code, rec.Body)
	}
}

func TestReadinessWhenDependenciesUp(t *testing.T) {
	var logs bytes.Buffer
	rec := serve(newTestRouter(t, stubPinger{}, &logs), httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"status":"ready"}` {
		t.Fatalf("readyz = %d %s", rec.Code, rec.Body)
	}
}

func TestReadinessWhenDependencyDownHidesInternals(t *testing.T) {
	var logs bytes.Buffer
	down := stubPinger{err: errors.New("dial tcp 10.0.0.5:5432: connection refused")}
	rec := serve(newTestRouter(t, down, &logs), httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("readyz when down = %d", rec.Code)
	}
	if body := rec.Body.String(); strings.Contains(body, "10.0.0.5") || strings.Contains(body, "refused") {
		t.Fatalf("readiness response leaks internals: %s", body)
	}
	if p := decodeProblem(t, rec); p.Code != "not_ready" || p.RequestID == "" {
		t.Fatalf("problem = %+v", p)
	}
	if !strings.Contains(logs.String(), "readiness check failed") {
		t.Fatalf("failure not logged for operators: %s", logs.String())
	}
}
