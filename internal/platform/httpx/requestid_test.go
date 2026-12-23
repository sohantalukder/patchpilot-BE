package httpx

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequestIDIsServerGenerated(t *testing.T) {
	var logs bytes.Buffer
	h := newTestRouter(t, stubPinger{}, &logs)

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set("X-Request-Id", "attacker-chosen")
	id := serve(h, req).Header().Get("X-Request-Id")
	if len(id) != 32 || id == "attacker-chosen" {
		t.Fatalf("request id = %q", id)
	}

	if next := serve(h, httptest.NewRequest(http.MethodGet, "/healthz", nil)).Header().Get("X-Request-Id"); next == id {
		t.Fatal("request ids repeat")
	}
}

func TestProblemCarriesRequestID(t *testing.T) {
	var logs bytes.Buffer
	rec := serve(newTestRouter(t, stubPinger{}, &logs), httptest.NewRequest(http.MethodGet, "/nope", nil))
	if p := decodeProblem(t, rec); p.RequestID == "" || p.RequestID != rec.Header().Get("X-Request-Id") {
		t.Fatalf("problem request id %q does not match header %q", p.RequestID, rec.Header().Get("X-Request-Id"))
	}
}
