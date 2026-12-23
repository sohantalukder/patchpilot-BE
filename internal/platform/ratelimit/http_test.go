package ratelimit

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type fixed struct {
	d   Decision
	err error
	n   int
}

func (f *fixed) Allow(context.Context, Rule, string) (Decision, error) { f.n++; return f.d, f.err }

func TestHTTPMiddleware(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	key := func(*http.Request) string { return "k" }
	tests := []struct {
		name, path string
		c          *fixed
		want       int
		calls      int
	}{
		{"other paths are not counted", "/healthz", &fixed{err: errors.New("down")}, 204, 0},
		{"allowed", "/v1/auth/login", &fixed{d: Decision{Allowed: true}}, 204, 1},
		{"over the limit", "/v1/auth/login", &fixed{d: Decision{RetryAfter: 1500 * time.Millisecond}}, 429, 1},
		{"limiter down fails closed", "/v1/auth/callback", &fixed{err: errors.New("down")}, 503, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			HTTP(tt.c, Rule{Name: "t"}, []string{"/v1/auth/"}, key, log)(ok).ServeHTTP(rec, httptest.NewRequest("GET", tt.path, nil))
			if rec.Code != tt.want || tt.c.n != tt.calls {
				t.Fatalf("status %d, calls %d; want %d, %d", rec.Code, tt.c.n, tt.want, tt.calls)
			}
			if tt.want == 429 && rec.Header().Get("Retry-After") != "2" {
				t.Fatalf("Retry-After = %q, want 2 (rounded up)", rec.Header().Get("Retry-After"))
			}
		})
	}
}
