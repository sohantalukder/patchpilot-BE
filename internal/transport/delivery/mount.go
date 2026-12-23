package delivery

import (
	"github.com/go-chi/chi/v5"

	"github.com/sohantalukder/patchpilot/api"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

// Mount registers this surface on r: REST operations from api/delivery.v1.yaml. It never serves Connect RPC (ADR-0010).
// The binary and the contract test both call it, so they serve the same routes.
func Mount(r chi.Router, h httpx.Health) {
	HandlerWithOptions(httpx.Handlers{Health: h, Docs: httpx.Docs{Title: "PatchPilot Delivery API", Spec: api.Delivery}}, ChiServerOptions{BaseRouter: r, ErrorHandlerFunc: httpx.InvalidRequest})
}
