package ingest

import (
	"net/http"
	"net/netip"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/sohantalukder/patchpilot/api"
	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/domain/monitor/intake"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/opslog"
	"github.com/sohantalukder/patchpilot/internal/platform/ratelimit"
)

// Rate limits (ADR-0036 §12): per client address before the body is read,
// per installation after. The SDK calls config at most once an hour.
var (
	AddressLimit        = ratelimit.Rule{Name: "monitor_address", Limit: 600, Window: time.Minute}
	ConfigInstallLimit  = ratelimit.Rule{Name: "monitor_config_installation", Limit: 6, Window: time.Minute}
	RecordsInstallLimit = ratelimit.Rule{Name: "monitor_records_installation", Limit: 20, Window: time.Minute}
	// AttachmentInstallLimit: an installation keeps at most 5 screenshots waiting.
	AttachmentInstallLimit = ratelimit.Rule{Name: "monitor_attachment_installation", Limit: 10, Window: time.Minute}
)

// maxInFlight bounds concurrent monitor calls; past it ingest sheds with 503
// so a flood can't queue up on its small database pool.
const maxInFlight = 32

// Deps is what the ingest surface needs. Monitor, Limits and Records may be
// nil only in the contract test, which serves health and docs.
type Deps struct {
	Health         httpx.Health
	Monitor        *intake.Service
	Keys           monitor.Keys
	Limits         ratelimit.Checker
	TrustedProxies []netip.Prefix
	// Records counts records by result: accepted, duplicate, invalid, refused.
	Records *prometheus.CounterVec
	// Countries looks a batch's client address up as a country for its errors (a *geoip.Countries; nil for none).
	Countries CountryLookup
}

// CountryLookup turns a client address into an ISO country code, "" when unknown.
type CountryLookup interface {
	Country(addr netip.Addr) string
}

// Mount registers this surface on r: REST operations from api/ingest.v1.yaml.
// The binary and the contract test both call it, so they serve the same routes.
func Mount(r chi.Router, d Deps) {
	r.Use(omitBodies)
	if d.Limits != nil {
		clientIP := func(req *http.Request) string { return d.Keys.LimitKey(ratelimit.ClientIP(req, d.TrustedProxies)) }
		r.Use(ratelimit.HTTP(d.Limits, AddressLimit, []string{"/v1/monitor/"}, clientIP, d.Health.Log))
	}
	r.Use(shed(maxInFlight))
	s := server{Handlers: httpx.Handlers{Health: d.Health, Docs: httpx.Docs{Title: "PatchPilot Ingest API", Spec: api.Ingest}},
		monitor: d.Monitor, keys: d.Keys, limits: d.Limits, records: d.Records, countries: d.Countries, trusted: d.TrustedProxies}
	HandlerWithOptions(s, ChiServerOptions{BaseRouter: r, ErrorHandlerFunc: httpx.InvalidRequest})
}

// omitBodies keeps every request and response body out of the ops request
// log, whatever DEBUG_CAPTURE says: they hold end users' data (ADR-0036 §12).
func omitBodies(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		opslog.OmitRequestBody(r.Context())
		opslog.OmitResponseBody(r.Context())
		next.ServeHTTP(w, r)
	})
}

// shed answers 503 to monitor calls past n at once.
func shed(n int) func(http.Handler) http.Handler {
	slots := make(chan struct{}, n)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
				next.ServeHTTP(w, r)
			default:
				w.Header().Set("Retry-After", "5")
				httpx.WriteProblem(w, r, http.StatusServiceUnavailable, "temporarily_unavailable", "Keep the batch and retry later.")
			}
		})
	}
}
