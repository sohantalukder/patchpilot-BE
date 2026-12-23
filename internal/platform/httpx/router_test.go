package httpx

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

var errInternalDetail = errors.New("parse failure near secret token abc")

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

func TestInvalidRequestDoesNotEchoTheError(t *testing.T) {
	rec := httptest.NewRecorder()
	InvalidRequest(rec, httptest.NewRequest(http.MethodGet, "/x?y=%zz", nil), errInternalDetail)
	p := decodeProblem(t, rec)
	if p.Status != http.StatusBadRequest || p.Code != "invalid_request" || strings.Contains(rec.Body.String(), "secret") {
		t.Fatalf("problem = %+v", p)
	}
}
