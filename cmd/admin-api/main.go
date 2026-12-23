// Command admin-api: Private staff API, Connect RPC for the staff dashboard plus REST health and docs (ADR-0010).
package main

import (
	"github.com/go-chi/chi/v5"

	"github.com/sohantalukder/patchpilot/internal/platform/config"
	"github.com/sohantalukder/patchpilot/internal/platform/service"
	"github.com/sohantalukder/patchpilot/internal/transport/admin"
)

func main() {
	service.Main("admin-api", config.Spec{DefaultHTTPAddr: "127.0.0.1:8081", DatabaseURLVar: "DATABASE_URL"}, func(r chi.Router, rt service.Runtime) error {
		admin.Mount(r, rt.Health)
		return nil
	})
}
