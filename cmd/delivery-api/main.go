// Command delivery-api: Public device-facing update delivery and event API.
package main

import (
	"github.com/go-chi/chi/v5"

	"github.com/sohantalukder/patchpilot/internal/platform/config"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/service"
	"github.com/sohantalukder/patchpilot/internal/transport/delivery"
)

func main() {
	service.Main("delivery-api", config.Spec{DefaultHTTPAddr: "127.0.0.1:8082", DatabaseURLVar: "DATABASE_URL"},
		func(r chi.Router, h httpx.Health) { delivery.HandlerFromMux(h, r) })
}
