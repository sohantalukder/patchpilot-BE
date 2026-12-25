package config

import (
	"strings"
	"testing"
)

func TestLoadWebhooks(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	const key, localKey = "0123456789abcdef0123456789abcdef", "webhook-secrets-key-local-dev-only-0001"
	tests := []struct {
		name    string
		env     Env
		vars    map[string]string
		wantErr string
	}{
		{"off", Production, map[string]string{}, ""},
		{"production", Production, map[string]string{"WEBHOOK_SECRET_KEY": key, "WEBHOOK_PROXY_URL": "http://egress:3129"}, ""},
		{"short key", Production, map[string]string{"WEBHOOK_SECRET_KEY": "short"}, "at least 32"},
		{"local key in production", Production, map[string]string{"WEBHOOK_SECRET_KEY": localKey}, "local development"},
		{"local key in development", Development, map[string]string{"WEBHOOK_SECRET_KEY": localKey}, ""},
		{"https proxy", Production, map[string]string{"WEBHOOK_SECRET_KEY": key, "WEBHOOK_PROXY_URL": "https://egress:3129"}, "http://"},
		{"loopback in test", Test, map[string]string{"WEBHOOK_SECRET_KEY": localKey, "WEBHOOK_TEST_ALLOW_LOOPBACK": "true"}, ""},
		{"loopback in development", Development, map[string]string{"WEBHOOK_TEST_ALLOW_LOOPBACK": "true"}, "only accepted when APP_ENV=test"},
		{"loopback in production", Production, map[string]string{"WEBHOOK_TEST_ALLOW_LOOPBACK": "true"}, "only accepted when APP_ENV=test"},
		{"loopback typo", Test, map[string]string{"WEBHOOK_TEST_ALLOW_LOOPBACK": "1"}, "true or unset"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w, err := LoadWebhooks(env(tt.vars), tt.env)
			if tt.wantErr == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("error = %v, want %q", err, tt.wantErr)
			}
			if err == nil && w.Enabled != (tt.vars["WEBHOOK_SECRET_KEY"] != "") {
				t.Errorf("enabled = %v", w.Enabled)
			}
			if err != nil && strings.Contains(err.Error(), key) {
				t.Error("error echoes the key")
			}
		})
	}
}
