package httpx

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPanicReturnsGenericProblem(t *testing.T) {
	var logs bytes.Buffer
	rec := serve(newTestRouter(t, stubPinger{}, &logs), httptest.NewRequest(http.MethodGet, "/panic", nil))
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "hunter2") {
		t.Fatalf("panic response = %d %s", rec.Code, rec.Body)
	}
	if p := decodeProblem(t, rec); p.Code != "internal" {
		t.Fatalf("problem = %+v", p)
	}
	if !strings.Contains(logs.String(), `"status":500`) {
		t.Fatalf("access log should record the 500: %s", logs.String())
	}
}

func TestBodyLimitRejectsDeclaredOversize(t *testing.T) {
	var logs bytes.Buffer
	req := httptest.NewRequest(http.MethodPost, "/echo", bytes.NewReader(make([]byte, DefaultBodyLimit+1)))
	if rec := serve(newTestRouter(t, stubPinger{}, &logs), req); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("declared oversize = %d", rec.Code)
	}
}

func TestBodyLimitCapsUndeclaredOversize(t *testing.T) {
	var logs bytes.Buffer
	body := io.MultiReader(bytes.NewReader(make([]byte, DefaultBodyLimit)), strings.NewReader("x"))
	req := httptest.NewRequest(http.MethodPost, "/echo", body)
	req.ContentLength = -1
	if rec := serve(newTestRouter(t, stubPinger{}, &logs), req); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("undeclared oversize = %d", rec.Code)
	}
}

func TestBodyLimitAllowsSmallBody(t *testing.T) {
	var logs bytes.Buffer
	req := httptest.NewRequest(http.MethodPost, "/echo", strings.NewReader("{}"))
	if rec := serve(newTestRouter(t, stubPinger{}, &logs), req); rec.Code != http.StatusNoContent {
		t.Fatalf("small body = %d", rec.Code)
	}
}

func TestSecurityHeaders(t *testing.T) {
	var logs bytes.Buffer
	rec := serve(newTestRouter(t, stubPinger{}, &logs), httptest.NewRequest(http.MethodGet, "/healthz", nil))
	for k, want := range map[string]string{
		"X-Content-Type-Options":  "nosniff",
		"Cache-Control":           "no-store",
		"Referrer-Policy":         "no-referrer",
		"Content-Security-Policy": "default-src 'none'; frame-ancestors 'none'",
	} {
		if got := rec.Header().Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
}

func TestAccessLogOmitsQueryString(t *testing.T) {
	var logs bytes.Buffer
	serve(newTestRouter(t, stubPinger{}, &logs), httptest.NewRequest(http.MethodGet, "/healthz?token=abc123", nil))
	if strings.Contains(logs.String(), "abc123") {
		t.Fatalf("access log leaked the query string: %s", logs.String())
	}
}
