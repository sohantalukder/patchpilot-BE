// Package config loads and validates process configuration from the environment.
// Every binary calls Load at startup and exits if validation fails.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
)

// Env is the deployment environment a process runs in.
type Env string

const (
	Development Env = "development"
	Test        Env = "test"
	Staging     Env = "staging"
	Production  Env = "production"
)

// LocalOnly reports whether the environment is a developer or CI machine.
func (e Env) LocalOnly() bool { return e == Development || e == Test }

// localPasswordMarker appears in every password used by the local compose stack.
// Any URL carrying it is refused outside development and test.
const localPasswordMarker = "local-dev-only"

// Spec describes what one binary needs from the environment.
type Spec struct {
	DefaultHTTPAddr string
	DatabaseURLVar  string
}

// Config is the validated configuration shared by all binaries.
type Config struct {
	Env         Env
	HTTPAddr    string
	DatabaseURL string
	LogLevel    slog.Level
}

// Load reads APP_ENV, HTTP_ADDR, LOG_LEVEL and the spec's database URL variable.
func Load(getenv func(string) string, spec Spec) (Config, error) {
	var errs []error
	cfg := Config{Env: Env(getenv("APP_ENV")), HTTPAddr: getenv("HTTP_ADDR"), DatabaseURL: getenv(spec.DatabaseURLVar)}

	switch cfg.Env {
	case Development, Test, Staging, Production:
	case "":
		errs = append(errs, errors.New("APP_ENV is required"))
	default:
		errs = append(errs, fmt.Errorf("APP_ENV %q is not one of development, test, staging, production", cfg.Env))
	}

	if cfg.HTTPAddr == "" {
		cfg.HTTPAddr = spec.DefaultHTTPAddr
	}

	if err := cfg.LogLevel.UnmarshalText([]byte(defaultString(getenv("LOG_LEVEL"), "info"))); err != nil {
		errs = append(errs, fmt.Errorf("LOG_LEVEL: %w", err))
	}

	if err := validateDatabaseURL(cfg.DatabaseURL, cfg.Env); err != nil {
		errs = append(errs, fmt.Errorf("%s: %w", spec.DatabaseURLVar, err))
	}

	return cfg, errors.Join(errs...)
}

func validateDatabaseURL(raw string, env Env) error {
	if raw == "" {
		return errors.New("is required")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.Host == "" {
		return errors.New("must be a postgres:// URL")
	}
	if env.LocalOnly() {
		return nil
	}
	if mode := u.Query().Get("sslmode"); mode != "verify-full" {
		return fmt.Errorf("sslmode must be verify-full outside development and test, got %q", mode)
	}
	if pw, _ := u.User.Password(); strings.Contains(pw, localPasswordMarker) {
		return errors.New("uses a local development password")
	}
	return nil
}

func defaultString(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
