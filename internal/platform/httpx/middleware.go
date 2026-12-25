package httpx

import (
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/go-chi/chi/v5/middleware"

	"github.com/sohantalukder/patchpilot/internal/platform/opslog"
)

// DefaultBodyLimit caps request bodies unless a route sets a lower limit.
const DefaultBodyLimit = 1 << 20

// accessLog records one line per request. It logs the path but never the
// query string, headers or body, which can carry tokens or personal data.
func accessLog(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)
			log.InfoContext(r.Context(), "request",
				"method", r.Method, "path", r.URL.Path, "status", ww.Status(),
				"duration_ms", time.Since(start).Milliseconds(), "request_id", RequestID(r.Context()))
		})
	}
}

// recoverer turns a handler panic into a generic 500 problem; the panic value
// and stack are logged and kept in ops.crashes, never sent to the client.
func recoverer(log *slog.Logger, sink *opslog.Sink) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				rec := recover()
				if rec == nil {
					return
				}
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				stack := string(debug.Stack())
				log.ErrorContext(r.Context(), "panic in handler", "panic", rec, "request_id", RequestID(r.Context()))
				sink.Crash(opslog.Crash{At: time.Now(), Source: opslog.SourceServer, Message: fmt.Sprint(rec), Stack: stack,
					RequestID: RequestID(r.Context()), URL: r.URL.Path, UserAgent: r.UserAgent()})
				WriteProblem(w, r, http.StatusInternalServerError, "internal", "")
			}()
			next.ServeHTTP(w, r)
		})
	}
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// BodyLimit rejects declared oversize bodies with 413 and caps undeclared ones;
// handlers that hit the cap get *http.MaxBytesError from Read.
func BodyLimit(n int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.ContentLength > n {
				WriteProblem(w, r, http.StatusRequestEntityTooLarge, "body_too_large", "")
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, n)
			next.ServeHTTP(w, r)
		})
	}
}
