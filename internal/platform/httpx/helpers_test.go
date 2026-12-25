package httpx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

type stubPinger struct{ err error }

func (p stubPinger) Ping(context.Context) error { return p.err }

// newTestRouter builds the baseline router with health routes and two test-only
// routes: /panic and a body-reading /echo.
func newTestRouter(t *testing.T, ready Pinger, logs *bytes.Buffer) http.Handler {
	t.Helper()
	log := slog.New(slog.NewJSONHandler(logs, nil))
	r := NewRouter(log, nil)
	h := Health{Log: log, Ready: ready}
	r.Get("/healthz", h.GetHealthz)
	r.Get("/readyz", h.GetReadyz)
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

func serve(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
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
