package httpx

import (
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"
)

// NewRouter returns a chi router with the baseline middleware. Surface routes
// are mounted from the generated OpenAPI server for that surface.
func NewRouter(log *slog.Logger) chi.Router {
	r := chi.NewRouter()
	r.Use(requestID, accessLog(log), recoverer(log), securityHeaders, BodyLimit(DefaultBodyLimit))
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		WriteProblem(w, r, http.StatusNotFound, "not_found", "")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		WriteProblem(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "")
	})
	return r
}
