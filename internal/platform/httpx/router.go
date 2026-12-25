package httpx

import (
	"github.com/sohantalukder/patchpilot/internal/platform/opslog"

	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
)

// NewRouter returns a chi router with the baseline middleware. Surface routes
// are mounted from the generated OpenAPI server for that surface.
func NewRouter(log *slog.Logger, sink *opslog.Sink) chi.Router {
	r := chi.NewRouter()
	r.Use(requestID, capture(sink), accessLog(log), recoverer(log, sink), securityHeaders, BodyLimit(DefaultBodyLimit))
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		WriteProblem(w, r, http.StatusNotFound, "not_found", "")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		WriteProblem(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "")
	})
	return r
}
