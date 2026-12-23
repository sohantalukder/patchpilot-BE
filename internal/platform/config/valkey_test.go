package config

import (
	"strings"
	"testing"
)

func TestLoadValkey(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	tests := []struct {
		name    string
		env     Env
		vars    map[string]string
		wantErr string
	}{
		{"local plain", Development, map[string]string{"VALKEY_URL": "redis://:valkey-local-dev-only@127.0.0.1:56379/0"}, ""},
		{"production tls", Production, map[string]string{"VALKEY_URL": "rediss://:s3cret@cache.internal:6380/0", "TRUSTED_PROXIES": "10.0.0.0/8, 192.168.1.4/32"}, ""},
		{"missing", Production, map[string]string{}, "VALKEY_URL is required"},
		{"wrong scheme", Development, map[string]string{"VALKEY_URL": "http://127.0.0.1:6379"}, "redis:// or rediss://"},
		{"plain in production", Production, map[string]string{"VALKEY_URL": "redis://:s3cret@cache:6379"}, "must use rediss"},
		{"local password in production", Production, map[string]string{"VALKEY_URL": "rediss://:valkey-local-dev-only@cache:6380"}, "local development password"},
		{"bad proxy", Development, map[string]string{"VALKEY_URL": "redis://127.0.0.1:6379", "TRUSTED_PROXIES": "10.0.0.1"}, "not a CIDR"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v, err := LoadValkey(env(tt.vars), tt.env)
			if tt.wantErr == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("error = %v, want %q", err, tt.wantErr)
			}
			if err == nil && strings.Contains(tt.name, "production tls") && len(v.TrustedProxies) != 2 {
				t.Fatalf("trusted proxies = %v", v.TrustedProxies)
			}
		})
	}
	if _, err := LoadValkey(env(map[string]string{"VALKEY_URL": "rediss://:topsecret@cache:1/0x"}), Production); err != nil && strings.Contains(err.Error(), "topsecret") {
		t.Fatal("error echoes the password")
	}
}
