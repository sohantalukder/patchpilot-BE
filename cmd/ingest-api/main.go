// Command ingest-api: public device-facing app monitoring ingest (ADR-0036).
// It runs apart from delivery-api, with its own role and pool, so a flood of
// records can't take the CPU and connections update checks need.
package main

import (
	"fmt"

	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/domain/monitor/intake"
	"github.com/sohantalukder/patchpilot/internal/platform/config"
	"github.com/sohantalukder/patchpilot/internal/platform/ratelimit"
	"github.com/sohantalukder/patchpilot/internal/platform/service"
	transport "github.com/sohantalukder/patchpilot/internal/transport/ingest"
)

func main() {
	service.Main("ingest-api", config.Spec{DefaultHTTPAddr: "127.0.0.1:8084", DatabaseURLVar: "DATABASE_URL"}, func(r chi.Router, rt service.Runtime) error {
		key, err := config.LoadMonitorKey(rt.Getenv, rt.Config.Env)
		if err != nil {
			return fmt.Errorf("invalid monitor configuration: %w", err)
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
			ConstLabels: prometheus.Labels{"service": "ingest-api"},
		})
		records := prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "patchpilot_monitor_records_total", Help: "Monitor records received, by result: accepted, duplicate, invalid, refused.",
		}, []string{"result"})
		rt.Metrics.Registry.MustRegister(fell, records, monitor.PartitionCollector(rt.Pool))
		keys := monitor.NewKeys(key)
		transport.Mount(r, transport.Deps{
			Health: rt.Health, Monitor: intake.NewService(rt.Pool, keys), Keys: keys,
			Limits: ratelimit.Fallback{Primary: primary, Local: ratelimit.NewLocal(), Fell: fell.Inc}, TrustedProxies: valkey.TrustedProxies,
			Records: records,
		})
		return nil
	})
}
