package httpx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type pinger struct{ err error }

func (p pinger) Ping(context.Context) error { return p.err }

func newTestRouter(t *testing.T, ready Pinger, logBuf *bytes.Buffer) http.Handler {
	t.Helper()
	r := NewRouter(slog.New(slog.NewJSONHandler(logBuf, nil)), ready)
	r.Get("/panic", func(http.ResponseWriter, *http.Request) { panic("db password is hunter2") })
	r.Post("/echo", func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.ReadAll(r.Body); err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				WriteProblem(w, r, http.StatusRequestEntityTooLarge, "body_too_large", "")
				return
			}
			WriteProblem(w, r, http.StatusBadRequest, "bad_body", "")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	return r
}

func do(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func decodeProblem(t *testing.T, rec *httptest.ResponseRecorder) Problem {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content-type = %q", ct)
	}
	var p Problem
	if err := json.NewDecoder(rec.Body).Decode(&p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestHealthAndReadiness(t *testing.T) {
	var logs bytes.Buffer
	ok := newTestRouter(t, pinger{}, &logs)
	if rec := do(ok, httptest.NewRequest(http.MethodGet, "/healthz", nil)); rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"status":"ok"}` {
		t.Fatalf("healthz = %d %s", rec.Code, rec.Body)
	}
	if rec := do(ok, httptest.NewRequest(http.MethodGet, "/readyz", nil)); rec.Code != 200 {
		t.Fatalf("readyz = %d", rec.Code)
	}

	down := newTestRouter(t, pinger{err: errors.New("dial tcp 10.0.0.5:5432: connection refused")}, &logs)
	rec := do(down, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("readyz when down = %d", rec.Code)
	}
	if body := rec.Body.String(); strings.Contains(body, "10.0.0.5") || strings.Contains(body, "refused") {
		t.Fatalf("readiness response leaks internals: %s", body)
	}
	if p := decodeProblem(t, rec); p.Code != "not_ready" || p.RequestID == "" {
		t.Fatalf("problem = %+v", p)
	}
}

func TestPanicReturnsGenericProblem(t *testing.T) {
	var logs bytes.Buffer
	rec := do(newTestRouter(t, pinger{}, &logs), httptest.NewRequest(http.MethodGet, "/panic", nil))
	if rec.Code != 500 || strings.Contains(rec.Body.String(), "hunter2") {
		t.Fatalf("panic response = %d %s", rec.Code, rec.Body)
	}
	if p := decodeProblem(t, rec); p.Code != "internal" {
		t.Fatalf("problem = %+v", p)
	}
	if !strings.Contains(logs.String(), `"status":500`) {
		t.Fatalf("access log should record the 500: %s", logs.String())
	}
}

func TestNotFoundAndMethodNotAllowed(t *testing.T) {
	var logs bytes.Buffer
	h := newTestRouter(t, pinger{}, &logs)
	if p := decodeProblem(t, do(h, httptest.NewRequest(http.MethodGet, "/nope", nil))); p.Status != 404 || p.Code != "not_found" {
		t.Fatalf("404 problem = %+v", p)
	}
	if p := decodeProblem(t, do(h, httptest.NewRequest(http.MethodDelete, "/healthz", nil))); p.Status != 405 {
		t.Fatalf("405 problem = %+v", p)
	}
}

func TestBodyLimit(t *testing.T) {
	var logs bytes.Buffer
	h := newTestRouter(t, pinger{}, &logs)

	declared := httptest.NewRequest(http.MethodPost, "/echo", bytes.NewReader(make([]byte, DefaultBodyLimit+1)))
	if rec := do(h, declared); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("declared oversize = %d", rec.Code)
	}

	undeclared := httptest.NewRequest(http.MethodPost, "/echo", io.MultiReader(bytes.NewReader(make([]byte, DefaultBodyLimit)), strings.NewReader("x")))
	undeclared.ContentLength = -1
	if rec := do(h, undeclared); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("undeclared oversize = %d", rec.Code)
	}

	if rec := do(h, httptest.NewRequest(http.MethodPost, "/echo", strings.NewReader("{}"))); rec.Code != http.StatusNoContent {
		t.Fatalf("small body = %d", rec.Code)
	}
}

func TestSecurityHeadersAndRequestID(t *testing.T) {
	var logs bytes.Buffer
	h := newTestRouter(t, pinger{}, &logs)
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	req.Header.Set("X-Request-Id", "attacker-chosen")
	rec := do(h, req)
	for k, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"Cache-Control":          "no-store",
		"Referrer-Policy":        "no-referrer",
	} {
		if got := rec.Header().Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if !strings.Contains(rec.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Error("missing frame-ancestors")
	}
	id := rec.Header().Get("X-Request-Id")
	if len(id) != 32 || id == "attacker-chosen" {
		t.Fatalf("request id = %q", id)
	}
	if id2 := do(h, httptest.NewRequest(http.MethodGet, "/healthz", nil)).Header().Get("X-Request-Id"); id2 == id {
		t.Fatal("request ids repeat")
	}
}

func TestServeShutsDownOnCancel(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := NewServer(addr, NewRouter(log, pinger{}), log)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, srv, log) }()

	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err := http.Get("http://" + addr + "/healthz")
		if err == nil {
			resp.Body.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("server never came up: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Serve returned %v", err)
		}
	case <-time.After(25 * time.Second):
		t.Fatal("Serve did not return after cancel")
	}
	if srv.ReadHeaderTimeout == 0 || srv.MaxHeaderBytes == 0 {
		t.Fatal("server limits not set")
	}
}
