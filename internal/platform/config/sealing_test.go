package config

import (
	"strings"
	"testing"
)

func TestPreviousSealingKeys(t *testing.T) {
	const key, old, localKey = "current-sealing-key-for-the-test-0001", "previous-sealing-key-for-the-test-001", "store-credentials-key-local-dev-only-0001"
	tests := []struct {
		name, key, previous string
		env                 Env
		wantErr             string
	}{
		{"none", key, "", Production, ""},
		{"rotating", key, old, Production, ""},
		{"no current key", "", old, Production, "needs"},
		{"same key", key, key, Production, "must differ"},
		{"short", key, "short", Production, "at least 32"},
		{"local value in production", key, localKey, Production, "local development"},
		{"local value in development", key, localKey, Development, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			vars := map[string]string{
				"STORE_CREDENTIAL_KEY": tt.key, "STORE_CREDENTIAL_KEY_PREVIOUS": tt.previous,
				"WEBHOOK_SECRET_KEY": tt.key, "WEBHOOK_SECRET_KEY_PREVIOUS": tt.previous,
				"IDP_TOKEN_KEY": tt.key, "IDP_TOKEN_KEY_PREVIOUS": tt.previous,
				"OIDC_ISSUER_URL": "https://id.example.com/realms/c", "OIDC_CLIENT_ID": "patchpilot", "OIDC_CLIENT_SECRET": "a-client-secret-value",
				"OIDC_REDIRECT_URL": "https://app.example.com/api/v1/auth/callback", "PUBLIC_ORIGIN": "https://app.example.com",
			}
			getenv := func(k string) string { return vars[k] }
			s, serr := LoadStore(getenv, tt.env)
			w, werr := LoadWebhooks(getenv, tt.env)
			o, oerr := LoadOIDC(getenv, tt.env)
			for name, err := range map[string]error{"store": serr, "webhooks": werr, "oidc": oerr} {
				if tt.wantErr == "" && err != nil {
					t.Fatalf("%s: unexpected error: %v", name, err)
				}
				if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
					t.Fatalf("%s: error = %v, want %q", name, err, tt.wantErr)
				}
				if err != nil && tt.previous != "" && strings.Contains(err.Error(), tt.previous) {
					t.Errorf("%s: error echoes the key", name)
				}
			}
			if serr == nil && (s.PreviousKey != tt.previous || w.PreviousKey != tt.previous || o.TokenKeyPrevious != tt.previous) {
				t.Errorf("previous keys = %q, %q, %q", s.PreviousKey, w.PreviousKey, o.TokenKeyPrevious)
			}
		})
	}
}
