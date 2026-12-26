package config

import (
	"strings"
	"testing"
)

func TestLoadStore(t *testing.T) {
	const key, localKey = "0123456789abcdef0123456789abcdef", "store-credentials-key-local-dev-only-0001"
	tests := []struct {
		name    string
		env     Env
		key     string
		wantErr string
	}{
		{"off", Production, "", ""},
		{"production", Production, key, ""},
		{"short key", Production, "short", "at least 32"},
		{"local key in production", Production, localKey, "local development"},
		{"local key in development", Development, localKey, ""},
		{"local key in test", Test, localKey, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, err := LoadStore(func(k string) string { return map[string]string{"STORE_CREDENTIAL_KEY": tt.key}[k] }, tt.env)
			if tt.wantErr == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("error = %v, want %q", err, tt.wantErr)
			}
			if err == nil && s.Enabled != (tt.key != "") {
				t.Errorf("enabled = %v", s.Enabled)
			}
			if err != nil && strings.Contains(err.Error(), tt.key) {
				t.Error("error echoes the key")
			}
		})
	}
}
