// Command delivery-api: Public device-facing update delivery (ADR-0015).
package main

import (
	"fmt"

	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/sohantalukder/patchpilot/internal/domain/delivery"
	"github.com/sohantalukder/patchpilot/internal/platform/config"
	"github.com/sohantalukder/patchpilot/internal/platform/objstore"
	"github.com/sohantalukder/patchpilot/internal/platform/ratelimit"
	"github.com/sohantalukder/patchpilot/internal/platform/service"
	transport "github.com/sohantalukder/patchpilot/internal/transport/delivery"
)

func main() {
	service.Main("delivery-api", config.Spec{DefaultHTTPAddr: "127.0.0.1:8082", DatabaseURLVar: "DATABASE_URL"}, func(r chi.Router, rt service.Runtime) error {
		storage, err := config.LoadStorage(rt.Getenv, rt.Config.Env, false, true)
		if err != nil {
			return fmt.Errorf("invalid storage configuration: %w", err)
		}
		valkey, err := config.LoadValkey(rt.Getenv, rt.Config.Env)
		if err != nil {
			return fmt.Errorf("invalid rate-limit configuration: %w", err)
		}
		primary, err := ratelimit.Open(valkey.URL)
		if err != nil {
			return err
		}
		fell := prometheus.NewCounter(prometheus.CounterOpts{
			Name: "patchpilot_ratelimit_fallback_total", Help: "Rate-limit checks answered by the per-process limiter because Valkey failed.",
			ConstLabels: prometheus.Labels{"service": "delivery-api"},
		})
		rt.Metrics.Registry.MustRegister(fell)
		transport.Mount(r, transport.Deps{
			Health: rt.Health, Checks: delivery.NewService(rt.Pool, objstore.Open(storage), rt.Log),
			Limits: ratelimit.Fallback{Primary: primary, Local: ratelimit.NewLocal(), Fell: fell.Inc}, TrustedProxies: valkey.TrustedProxies,
		})
		return nil
	})
}
