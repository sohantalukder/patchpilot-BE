// Command customer-api: Customer management API (tenant-scoped REST).
package main

import (
	"github.com/go-chi/chi/v5"

	"github.com/sohantalukder/patchpilot/internal/platform/config"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/service"
	"github.com/sohantalukder/patchpilot/internal/transport/customer"
)

func main() {
	service.Main("customer-api", config.Spec{DefaultHTTPAddr: "127.0.0.1:8080", DatabaseURLVar: "DATABASE_URL"},
		func(r chi.Router, h httpx.Health) { customer.HandlerFromMux(h, r) })
}
