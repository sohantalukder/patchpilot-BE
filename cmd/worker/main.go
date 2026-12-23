// Command worker: Background job worker. In P1 it only exposes private health endpoints; jobs arrive with River in a later slice.
package main

import (
	"github.com/go-chi/chi/v5"

	"github.com/sohantalukder/patchpilot/internal/platform/config"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/service"
)

func main() {
	service.Main("worker", config.Spec{DefaultHTTPAddr: "127.0.0.1:8083", DatabaseURLVar: "DATABASE_URL"},
		func(r chi.Router, h httpx.Health) {
			r.Get("/healthz", h.GetHealthz)
			r.Get("/readyz", h.GetReadyz)
		})
}
