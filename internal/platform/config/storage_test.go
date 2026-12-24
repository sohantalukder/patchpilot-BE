package config

import (
	"strings"
	"testing"
)

func TestLoadStorage(t *testing.T) {
	local := map[string]string{
		"S3_ENDPOINT": "http://127.0.0.1:58333", "S3_ACCESS_KEY_ID": "pp-worker", "S3_SECRET_ACCESS_KEY": "pp-worker-local-dev-only",
		"S3_STAGING_BUCKET": "pp-staging", "S3_VERIFIED_BUCKET": "pp-verified",
	}
	with := func(changes map[string]string) func(string) string {
		m := map[string]string{}
		for k, v := range local {
			m[k] = v
		}
		for k, v := range changes {
			m[k] = v
		}
		return func(k string) string { return m[k] }
	}
	prod := map[string]string{"S3_ENDPOINT": "https://acct.r2.cloudflarestorage.com", "S3_SECRET_ACCESS_KEY": "r2-secret"}
	tests := []struct {
		name     string
		env      Env
		verified bool
		changes  map[string]string
		wantErr  string
	}{
		{"local worker", Development, true, nil, ""},
		{"local customer ignores verified bucket", Development, false, map[string]string{"S3_VERIFIED_BUCKET": ""}, ""},
		{"missing staging bucket", Development, true, map[string]string{"S3_STAGING_BUCKET": ""}, "S3_STAGING_BUCKET is required"},
		{"production https", Production, true, prod, ""},
		{"missing endpoint", Development, false, map[string]string{"S3_ENDPOINT": ""}, "S3_ENDPOINT is required"},
		{"missing secret", Development, false, map[string]string{"S3_SECRET_ACCESS_KEY": ""}, "S3_SECRET_ACCESS_KEY is required"},
		{"missing verified bucket", Development, true, map[string]string{"S3_VERIFIED_BUCKET": ""}, "S3_VERIFIED_BUCKET is required"},
		{"endpoint with path", Development, false, map[string]string{"S3_ENDPOINT": "http://127.0.0.1:58333/bucket"}, "only a scheme and host"},
		{"endpoint with credentials", Development, false, map[string]string{"S3_ENDPOINT": "http://k:s@127.0.0.1:58333"}, "only a scheme and host"},
		{"plain http in production", Production, false, map[string]string{"S3_ENDPOINT": "http://acct.r2.cloudflarestorage.com", "S3_SECRET_ACCESS_KEY": "r2-secret"}, "must use https"},
		{"local secret in production", Production, false, map[string]string{"S3_ENDPOINT": "https://acct.r2.cloudflarestorage.com"}, "local development secret"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, err := LoadStorage(with(tt.changes), tt.env, true, tt.verified)
			if tt.wantErr == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("error = %v, want %q", err, tt.wantErr)
			}
			if err == nil && s.Region != "auto" {
				t.Fatalf("region = %q, want auto", s.Region)
			}
			if err != nil && strings.Contains(err.Error(), "local-dev-only") {
				t.Fatal("error echoes the secret")
			}
		})
	}
}

func TestLoadStorageVerifiedOnly(t *testing.T) {
	get := func(k string) string {
		return map[string]string{"S3_ENDPOINT": "http://127.0.0.1:58333", "S3_ACCESS_KEY_ID": "pp-delivery-api",
			"S3_SECRET_ACCESS_KEY": "pp-delivery-api-local-dev-only", "S3_VERIFIED_BUCKET": "pp-verified"}[k]
	}
	s, err := LoadStorage(get, Development, false, true)
	if err != nil || s.StagingBucket != "" || s.VerifiedBucket != "pp-verified" {
		t.Fatalf("LoadStorage = %+v, %v", s, err)
	}
}
