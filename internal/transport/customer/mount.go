package customer

import (
	"github.com/go-chi/chi/v5"

	"github.com/sohantalukder/patchpilot/api"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/transport/status"
)

// Mount registers this surface on r: REST operations from api/customer.v1.yaml and the dashboard's Connect RPC services (ADR-0010).
// The binary and the contract test both call it, so they serve the same routes.
func Mount(r chi.Router, h httpx.Health) {
	HandlerFromMux(httpx.Handlers{Health: h, Docs: httpx.Docs{Title: "PatchPilot Customer API", Spec: api.Customer}}, r)
	status.Mount(r, h)
}
