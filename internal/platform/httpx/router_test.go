package httpx

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestUnknownRouteIsProblem404(t *testing.T) {
	var logs bytes.Buffer
	rec := serve(newTestRouter(t, stubPinger{}, &logs), httptest.NewRequest(http.MethodGet, "/nope", nil))
	if p := decodeProblem(t, rec); p.Status != http.StatusNotFound || p.Code != "not_found" {
		t.Fatalf("404 problem = %+v", p)
	}
}

func TestWrongMethodIsProblem405(t *testing.T) {
	var logs bytes.Buffer
	rec := serve(newTestRouter(t, stubPinger{}, &logs), httptest.NewRequest(http.MethodDelete, "/healthz", nil))
	if p := decodeProblem(t, rec); p.Status != http.StatusMethodNotAllowed || p.Code != "method_not_allowed" {
		t.Fatalf("405 problem = %+v", p)
	}
}
