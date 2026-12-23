package config

import (
	"log/slog"
	"strings"
	"testing"
)

var spec = Spec{DefaultHTTPAddr: "127.0.0.1:8080", DatabaseURLVar: "DATABASE_URL"}

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoad(t *testing.T) {
	const localURL = "postgres://pp_customer_api:pp_customer_api-local-dev-only@127.0.0.1:55432/patchpilot?sslmode=disable"
	const prodURL = "postgres://pp_customer_api:s3cret@db.internal:5432/patchpilot?sslmode=verify-full"

	tests := []struct {
		name    string
		vars    map[string]string
		wantErr string
	}{
		{"development accepts local url", map[string]string{"APP_ENV": "development", "DATABASE_URL": localURL}, ""},
		{"production accepts verify-full", map[string]string{"APP_ENV": "production", "DATABASE_URL": prodURL}, ""},
		{"missing env", map[string]string{"DATABASE_URL": localURL}, "APP_ENV is required"},
		{"unknown env", map[string]string{"APP_ENV": "prod", "DATABASE_URL": localURL}, "not one of"},
		{"missing database url", map[string]string{"APP_ENV": "development"}, "DATABASE_URL: is required"},
		{"non-postgres url", map[string]string{"APP_ENV": "development", "DATABASE_URL": "mysql://x@y/z"}, "must be a postgres"},
		{"production rejects sslmode disable", map[string]string{"APP_ENV": "production", "DATABASE_URL": strings.Replace(prodURL, "verify-full", "disable", 1)}, "verify-full"},
		{"staging rejects sslmode require", map[string]string{"APP_ENV": "staging", "DATABASE_URL": strings.Replace(prodURL, "verify-full", "require", 1)}, "verify-full"},
		{"production rejects local password", map[string]string{"APP_ENV": "production", "DATABASE_URL": strings.Replace(localURL, "disable", "verify-full", 1)}, "local development password"},
		{"bad log level", map[string]string{"APP_ENV": "development", "DATABASE_URL": localURL, "LOG_LEVEL": "loud"}, "LOG_LEVEL"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(env(tt.vars), spec)
			if tt.wantErr == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("error = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(map[string]string{"APP_ENV": "test", "DATABASE_URL": "postgres://u@h/db"}), spec)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != spec.DefaultHTTPAddr || cfg.LogLevel != slog.LevelInfo {
		t.Fatalf("defaults not applied: %+v", cfg)
	}
}

func TestErrorsDoNotEchoDatabaseURL(t *testing.T) {
	_, err := Load(env(map[string]string{"APP_ENV": "production", "DATABASE_URL": "postgres://u:topsecret@h/db?sslmode=disable"}), spec)
	if err == nil || strings.Contains(err.Error(), "topsecret") {
		t.Fatalf("error must not contain the password: %v", err)
	}
}
