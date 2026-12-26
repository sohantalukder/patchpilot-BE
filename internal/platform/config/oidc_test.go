package config

import (
	"strings"
	"testing"
)

func oidcEnv(overrides map[string]string) func(string) string {
	m := map[string]string{
		"OIDC_ISSUER_URL":    "https://id.example.com/realms/customer",
		"OIDC_CLIENT_ID":     "customer-api",
		"OIDC_CLIENT_SECRET": "s3cret",
		"OIDC_REDIRECT_URL":  "https://app.example.com/api/v1/auth/callback",
		"PUBLIC_ORIGIN":      "https://app.example.com",
	}
	for k, v := range overrides {
		m[k] = v
	}
	return func(k string) string { return m[k] }
}

func TestLoadOIDC(t *testing.T) {
	tests := []struct {
		name      string
		env       Env
		overrides map[string]string
		wantErr   string
	}{
		{"production https", Production, nil, ""},
		{"development http on loopback", Development, map[string]string{
			"OIDC_ISSUER_URL":    "http://127.0.0.1:58080/realms/patchpilot-customer",
			"OIDC_CLIENT_SECRET": "patchpilot-customer-api-local-dev-only",
			"OIDC_REDIRECT_URL":  "http://127.0.0.1:3000/api/v1/auth/callback",
			"PUBLIC_ORIGIN":      "http://127.0.0.1:3000",
		}, ""},
		{"missing secret", Production, map[string]string{"OIDC_CLIENT_SECRET": ""}, "OIDC_CLIENT_SECRET is required"},
		{"http issuer in production", Production, map[string]string{"OIDC_ISSUER_URL": "http://id.example.com/realms/x"}, "OIDC_ISSUER_URL must use https"},
		{"local secret in production", Production, map[string]string{"OIDC_CLIENT_SECRET": "x-local-dev-only"}, "local development secret"},
		{"origin with path", Production, map[string]string{"PUBLIC_ORIGIN": "https://app.example.com/app"}, "bare origin"},
		{"redirect on another host", Production, map[string]string{"OIDC_REDIRECT_URL": "https://evil.example/api/v1/auth/callback"}, "must be on PUBLIC_ORIGIN"},
		{"credentials in issuer", Production, map[string]string{"OIDC_ISSUER_URL": "https://u:p@id.example.com/r"}, "without credentials"},
		{"several ACR values", Production, map[string]string{"OIDC_REQUIRED_ACR": "mfa pwd"}, "one ACR value"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := LoadOIDC(oidcEnv(tt.overrides), tt.env)
			if tt.wantErr == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tt.wantErr)) {
				t.Fatalf("error = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestLoadOIDCErrorsDoNotEchoSecret(t *testing.T) {
	_, err := LoadOIDC(oidcEnv(map[string]string{"OIDC_CLIENT_SECRET": "topsecret-local-dev-only"}), Production)
	if err == nil || strings.Contains(err.Error(), "topsecret") {
		t.Fatalf("error must not contain the secret: %v", err)
	}
}

func TestLoadStaffOIDCRequiresACR(t *testing.T) {
	if _, err := LoadStaffOIDC(oidcEnv(nil), Production); err == nil || !strings.Contains(err.Error(), "OIDC_REQUIRED_ACR is required") {
		t.Fatalf("error = %v, want OIDC_REQUIRED_ACR is required", err)
	}
	c, err := LoadStaffOIDC(oidcEnv(map[string]string{"OIDC_REQUIRED_ACR": "mfa"}), Production)
	if err != nil || c.RequiredACR != "mfa" {
		t.Fatalf("config = %+v, err %v", c, err)
	}
}

func TestLoadCustomerOIDCRequiresStepUpTwoFactorOutsideDevelopment(t *testing.T) {
	if _, err := LoadCustomerOIDC(oidcEnv(nil), Production); err == nil || !strings.Contains(err.Error(), "OIDC_STEPUP_REQUIRE_2FA=true is required") {
		t.Fatalf("error = %v, want OIDC_STEPUP_REQUIRE_2FA=true is required", err)
	}
	if _, err := LoadCustomerOIDC(oidcEnv(nil), Development); err != nil {
		t.Fatalf("development: %v", err)
	}
	if _, err := LoadCustomerOIDC(oidcEnv(map[string]string{"OIDC_STEPUP_REQUIRE_2FA": "true"}), Production); err == nil || !strings.Contains(err.Error(), "EMAIL_CODE_REQUIRED=true is required") {
		t.Fatalf("error = %v, want EMAIL_CODE_REQUIRED=true is required", err)
	}
	c, err := LoadCustomerOIDC(oidcEnv(map[string]string{"OIDC_STEPUP_REQUIRE_2FA": "true", "OIDC_STEPUP_ACR": "mfa", "EMAIL_CODE_REQUIRED": "true"}), Production)
	if err != nil || !c.StepUpRequiresTwoFactor || c.StepUpACR != "mfa" || !c.EmailCodeRequired {
		t.Fatalf("config = %+v, err %v", c, err)
	}
	for name, env := range map[string]map[string]string{
		"ACR with a space": {"OIDC_STEPUP_REQUIRE_2FA": "true", "OIDC_STEPUP_ACR": "mfa level"},
		"not a boolean":    {"OIDC_STEPUP_REQUIRE_2FA": "yes"},
		"code not boolean": {"OIDC_STEPUP_REQUIRE_2FA": "true", "EMAIL_CODE_REQUIRED": "on"},
	} {
		if _, err := LoadCustomerOIDC(oidcEnv(env), Production); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestLoadOIDCTwoFactorOptions(t *testing.T) {
	c, err := LoadOIDC(oidcEnv(map[string]string{
		"OIDC_2FA_SETUP_PARAMS": "kc_action=CONFIGURE_TOTP", "OIDC_ACCOUNT_SECURITY_URL": "https://idp.example.com/account/security",
	}), Production)
	if err != nil || c.TwoFactorSetupParams.Get("kc_action") != "CONFIGURE_TOTP" || c.AccountSecurityURL != "https://idp.example.com/account/security" {
		t.Fatalf("config = %+v, err %v", c, err)
	}
	for name, env := range map[string]map[string]string{
		"overrides prompt":        {"OIDC_2FA_SETUP_PARAMS": "prompt=none"},
		"overrides redirect":      {"OIDC_2FA_SETUP_PARAMS": "kc_action=CONFIGURE_TOTP&redirect_uri=https://evil.example"},
		"plain http account page": {"OIDC_ACCOUNT_SECURITY_URL": "http://idp.example.com/account"},
	} {
		if _, err := LoadOIDC(oidcEnv(env), Production); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestLoadOIDCAccountActions(t *testing.T) {
	c, err := LoadOIDC(oidcEnv(map[string]string{"OIDC_PROFILE_PARAMS": "kc_action=UPDATE_PROFILE", "OIDC_PASSWORD_PARAMS": "kc_action=UPDATE_PASSWORD"}), Production)
	if err != nil || c.AccountActions["profile"].Get("kc_action") != "UPDATE_PROFILE" || c.AccountActions["email"] != nil {
		t.Fatalf("config = %+v, err %v", c.AccountActions, err)
	}
	if _, err := LoadOIDC(oidcEnv(map[string]string{"OIDC_EMAIL_PARAMS": "redirect_uri=https://evil.example"}), Production); err == nil {
		t.Fatal("an account action overriding redirect_uri was accepted")
	}
}
