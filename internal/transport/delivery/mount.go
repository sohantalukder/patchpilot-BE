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

// Rate limits for device checks (ADR-0015 §8) and events (ADR-0017 §2): per
// client address before the body is read, per installation after.
var (
	AddressLimit            = ratelimit.Rule{Name: "delivery_address", Limit: 600, Window: time.Minute}
	InstallationLimit       = ratelimit.Rule{Name: "delivery_installation", Limit: 30, Window: time.Minute}
	EventsAddressLimit      = ratelimit.Rule{Name: "events_address", Limit: 600, Window: time.Minute}
	EventsInstallationLimit = ratelimit.Rule{Name: "events_installation", Limit: 10, Window: time.Minute}
)

// Deps is what the delivery surface needs. Checks and Limits may be nil only
// in the contract test, which serves health and docs.
type Deps struct {
	Health         httpx.Health
	Checks         *delivery.Service
	Limits         ratelimit.Checker
	TrustedProxies []netip.Prefix
	// Countries looks event batches' client addresses up as a country (a *geoip.Countries, nil for none).
	Countries CountryLookup
}

// CountryLookup turns a client address into an ISO country code, "" when unknown.
type CountryLookup interface {
	Country(addr netip.Addr) string
}

// Mount registers this surface on r: REST operations from api/delivery.v1.yaml. It never serves Connect RPC (ADR-0010).
// The binary and the contract test both call it, so they serve the same routes.
func Mount(r chi.Router, d Deps) {
	if d.Limits != nil {
		clientIP := func(req *http.Request) string { return ratelimit.ClientIP(req, d.TrustedProxies) }
		r.Use(ratelimit.HTTP(d.Limits, AddressLimit, []string{"/v1/check", "/v1/data/check", "/v1/store/check"}, clientIP, d.Health.Log))
		r.Use(ratelimit.HTTP(d.Limits, EventsAddressLimit, []string{"/v1/events"}, clientIP, d.Health.Log))
	}
	s := server{Handlers: httpx.Handlers{Health: d.Health, Docs: httpx.Docs{Title: "PatchPilot Delivery API", Spec: api.Delivery}}, checks: d.Checks, limits: d.Limits, trusted: d.TrustedProxies, countries: d.Countries}
	HandlerWithOptions(s, ChiServerOptions{BaseRouter: r, ErrorHandlerFunc: httpx.InvalidRequest})
}
