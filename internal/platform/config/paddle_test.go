package config

import (
	"strings"
	"testing"
)

func TestLoadPaddle(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	const sandboxKey, liveKey, secret = "pdl_sdbx_apikey_abc", "pdl_live_apikey_abc", "pdl_ntfset_0123456789"
	tests := []struct {
		name    string
		env     Env
		vars    map[string]string
		wantErr string
		enabled bool
	}{
		{"off", Production, map[string]string{}, "", false},
		{"sandbox", Development, map[string]string{"PADDLE_API_KEY": sandboxKey, "PADDLE_WEBHOOK_SECRET": secret}, "", true},
		{"live", Production, map[string]string{"PADDLE_API_KEY": liveKey, "PADDLE_WEBHOOK_SECRET": secret, "PADDLE_ENVIRONMENT": "production"}, "", true},
		{"only one key", Production, map[string]string{"PADDLE_API_KEY": sandboxKey}, "or neither", true},
		{"key from other environment", Production, map[string]string{"PADDLE_API_KEY": sandboxKey, "PADDLE_WEBHOOK_SECRET": secret, "PADDLE_ENVIRONMENT": "production"}, "doesn't belong", true},
		{"live in development", Development, map[string]string{"PADDLE_API_KEY": liveKey, "PADDLE_WEBHOOK_SECRET": secret, "PADDLE_ENVIRONMENT": "production"}, "sandbox only", true},
		{"unknown environment", Production, map[string]string{"PADDLE_API_KEY": sandboxKey, "PADDLE_WEBHOOK_SECRET": secret, "PADDLE_ENVIRONMENT": "live"}, "sandbox or production", true},
		{"short secret", Production, map[string]string{"PADDLE_API_KEY": sandboxKey, "PADDLE_WEBHOOK_SECRET": "x"}, "too short", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, err := LoadPaddle(env(tt.vars), tt.env)
			if tt.wantErr == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("error = %v, want %q", err, tt.wantErr)
			}
			if p.Enabled != tt.enabled {
				t.Errorf("enabled = %v, want %v", p.Enabled, tt.enabled)
			}
			if err != nil && strings.Contains(err.Error(), "abc") {
				t.Error("error echoes the key")
			}
		})
	}
}
