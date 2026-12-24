package delivery

import (
	"net/http"
	"net/netip"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/sohantalukder/patchpilot/api"
	"github.com/sohantalukder/patchpilot/internal/domain/delivery"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/ratelimit"
)

// Rate limits for device checks (ADR-0015 §8): per client address before the
// body is read, per installation after.
var (
	AddressLimit      = ratelimit.Rule{Name: "delivery_address", Limit: 600, Window: time.Minute}
	InstallationLimit = ratelimit.Rule{Name: "delivery_installation", Limit: 30, Window: time.Minute}
)

// Deps is what the delivery surface needs. Checks and Limits may be nil only
// in the contract test, which serves health and docs.
type Deps struct {
	Health         httpx.Health
	Checks         *delivery.Service
	Limits         ratelimit.Checker
	TrustedProxies []netip.Prefix
}

// Mount registers this surface on r: REST operations from api/delivery.v1.yaml. It never serves Connect RPC (ADR-0010).
// The binary and the contract test both call it, so they serve the same routes.
func Mount(r chi.Router, d Deps) {
	if d.Limits != nil {
		clientIP := func(req *http.Request) string { return ratelimit.ClientIP(req, d.TrustedProxies) }
		r.Use(ratelimit.HTTP(d.Limits, AddressLimit, []string{"/v1/check"}, clientIP, d.Health.Log))
	}
	s := server{Handlers: httpx.Handlers{Health: d.Health, Docs: httpx.Docs{Title: "PatchPilot Delivery API", Spec: api.Delivery}}, checks: d.Checks, limits: d.Limits}
	HandlerWithOptions(s, ChiServerOptions{BaseRouter: r, ErrorHandlerFunc: httpx.InvalidRequest})
}
