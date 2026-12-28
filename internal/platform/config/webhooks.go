package config

import (
	"errors"
	"net/url"
	"strings"
)

// Webhooks configures alert webhooks (ADR-0026). Enabled is false without
// WEBHOOK_SECRET_KEY: endpoints can't be created and nothing is delivered.
type Webhooks struct {
	Enabled   bool
	SecretKey string
	// PreviousKey still opens secrets during a rotation (docs/ops/key-rotation.md).
	PreviousKey string
	// Proxy is the egress proxy's webhook port (worker only, ADR-0024).
	Proxy *url.URL
	// AllowLoopback lets integration tests deliver to an httptest server.
	AllowLoopback bool
}

// LoadWebhooks reads WEBHOOK_SECRET_KEY (at least 32 characters; the same
// value in customer-api and the worker), WEBHOOK_PROXY_URL (http URL of the
// proxy) and WEBHOOK_TEST_ALLOW_LOOPBACK, which only the test environment accepts.
func LoadWebhooks(getenv func(string) string, env Env) (Webhooks, error) {
	w := Webhooks{SecretKey: getenv("WEBHOOK_SECRET_KEY"), Enabled: getenv("WEBHOOK_SECRET_KEY") != "", PreviousKey: getenv("WEBHOOK_SECRET_KEY_PREVIOUS")}
	errs := []error{previousKeyErr("WEBHOOK_SECRET_KEY", w.SecretKey, w.PreviousKey, env)}
	if w.Enabled && len(w.SecretKey) < 32 {
		errs = append(errs, errors.New("WEBHOOK_SECRET_KEY must be at least 32 characters"))
	}
	if !env.LocalOnly() && strings.Contains(w.SecretKey, localPasswordMarker) {
		errs = append(errs, errors.New("WEBHOOK_SECRET_KEY is a local development value"))
	}
	if raw := getenv("WEBHOOK_PROXY_URL"); raw != "" {
		u, err := url.Parse(raw)
		if err != nil || u.Scheme != "http" || u.Host == "" {
			errs = append(errs, errors.New("WEBHOOK_PROXY_URL must be an http:// URL of the egress proxy"))
		} else {
			w.Proxy = u
		}
	}
	switch getenv("WEBHOOK_TEST_ALLOW_LOOPBACK") {
	case "":
	case "true":
		if env != Test {
			errs = append(errs, errors.New("WEBHOOK_TEST_ALLOW_LOOPBACK is only accepted when APP_ENV=test"))
		}
		w.AllowLoopback = true
	default:
		errs = append(errs, errors.New("WEBHOOK_TEST_ALLOW_LOOPBACK must be true or unset"))
	}
	return w, errors.Join(errs...)
}
