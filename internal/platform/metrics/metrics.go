// Package metrics is each binary's Prometheus registry and its private
// /metrics listener (P12). Metrics never go on a binary's main router: the
// web apps proxy /api/* to their API, so a route there would be public.
// Labels are bounded: route patterns, never raw paths, IDs or tenants.
package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
)

// Metrics is one binary's registry and the HTTP metrics its middleware records.
type Metrics struct {
	Registry *prometheus.Registry
	requests *prometheus.CounterVec
	duration *prometheus.HistogramVec
}

// New registers the Go runtime, process and HTTP metrics for service.
func New(service string) *Metrics {
	reg := prometheus.NewRegistry()
	m := &Metrics{
		Registry: reg,
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "patchpilot_http_requests_total", Help: "HTTP requests by route pattern, method and status class.",
			ConstLabels: prometheus.Labels{"service": service},
		}, []string{"route", "method", "code"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "patchpilot_http_request_duration_seconds", Help: "HTTP request duration by route pattern.",
			ConstLabels: prometheus.Labels{"service": service},
			Buckets:     []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10},
		}, []string{"route"}),
	}
	reg.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}), m.requests, m.duration)
	return m
}
