package rpcx

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func guarded() http.Handler {
	return guard(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }))
}

func TestGuardRejectsNonPost(t *testing.T) {
	rec := httptest.NewRecorder()
	guarded().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/svc/Method", nil))
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != http.MethodPost {
		t.Fatalf("GET = %d allow=%q", rec.Code, rec.Header().Get("Allow"))
	}
}

func TestGuardRejectsGRPCAndUnknownContentTypes(t *testing.T) {
	for _, ct := range []string{"application/grpc", "application/grpc-web+proto", "text/plain", ""} {
		req := httptest.NewRequest(http.MethodPost, "/svc/Method", strings.NewReader("{}"))
		req.Header.Set("Content-Type", ct)
		rec := httptest.NewRecorder()
		guarded().ServeHTTP(rec, req)
		if rec.Code != http.StatusUnsupportedMediaType {
			t.Errorf("content-type %q = %d, want 415", ct, rec.Code)
		}
	}
}

func TestGuardAdmitsConnectUnary(t *testing.T) {
	for _, ct := range []string{"application/json", "application/json; charset=utf-8", "application/proto"} {
		req := httptest.NewRequest(http.MethodPost, "/svc/Method", strings.NewReader("{}"))
		req.Header.Set("Content-Type", ct)
		rec := httptest.NewRecorder()
		guarded().ServeHTTP(rec, req)
		if rec.Code != http.StatusNoContent {
			t.Errorf("content-type %q = %d, want passed through", ct, rec.Code)
		}
	}
}
