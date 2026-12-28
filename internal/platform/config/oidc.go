package config

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// OIDC is one surface's sign-in configuration (ADR-0003).
type OIDC struct {
	IssuerURL    string // OIDC issuer; discovery is fetched from it
	ClientID     string
	ClientSecret string
	RedirectURL  string // the app's callback, e.g. https://app.example.com/api/v1/auth/callback
	PublicOrigin string // the browser-facing app origin; RPC calls must carry it as Origin
	// RequiredACR, when set, is requested as acr_values and must equal the ID
	// token's acr claim. Staff sign-in requires it (ADR-0003: MFA proven by the IdP).
	RequiredACR string
	// StepUpACR, when set, is requested as acr_values on a step-up sign-in, and
	// an ID token with that acr counts as proving a second factor.
	StepUpACR string
	// StepUpRequiresTwoFactor: a session records its auth_time only when its
	// sign-in proved a second factor (amr or StepUpACR). Approvals, exports and
	// other step-up actions need a recent auth_time, so they need 2FA. Customer
	// sign-in requires it outside development and test (founder decision 2026-12-26).
	StepUpRequiresTwoFactor bool
	// EmailCodeRequired: every sign-in that proved no second factor at the IdP
	// waits for a 6-digit code PatchPilot emails (needs SMTP_URL). Customer
	// sign-in requires it outside development and test (founder decision 2026-12-26).
	EmailCodeRequired bool
	// TwoFactorSetupParams are added to a two-factor setup sign-in for an IdP
	// that needs its own parameter to run authenticator setup. Usually not
	// needed: a setup sign-in also asks for StepUpACR, and an IdP that maps it
	// to MFA sets up a factor when the person has none. The console offers
	// "Turn on" when either is set.
	TwoFactorSetupParams url.Values
	// AccountActions are the IdP parameters that open its own form to edit the
	// profile ("profile": name, username), change the sign-in email ("email")
	// or change the password ("password"), e.g. Keycloak kc_action=UPDATE_PROFILE.
	// The console offers only the actions configured here.
	AccountActions map[string]url.Values
	// AccountSecurityURL is the IdP page where a person manages or removes
	// their factors. Empty means the console shows no link.
	AccountSecurityURL string
	// ProfileAPIURL is the IdP's own-account API (Keycloak: {issuer}/account),
	// called with the person's access token so the console edits name and
	// username in place. When set, each session keeps the IdP refresh token,
	// sealed under IDP_TOKEN_KEY (founder decision 2026-12-26).
	ProfileAPIURL string
	// TokenKey and TokenKeyPrevious are IDP_TOKEN_KEY and, during a rotation,
	// IDP_TOKEN_KEY_PREVIOUS (docs/ops/key-rotation.md).
	TokenKey, TokenKeyPrevious string
}

// LoadOIDC reads OIDC_ISSUER_URL, OIDC_CLIENT_ID, OIDC_CLIENT_SECRET,
// OIDC_REDIRECT_URL, PUBLIC_ORIGIN and the optional OIDC_REQUIRED_ACR. Outside development and test every URL
// must be https and the secret must not be a local placeholder.
func LoadOIDC(getenv func(string) string, env Env) (OIDC, error) {
	var errs []error
	c := OIDC{
		IssuerURL:    getenv("OIDC_ISSUER_URL"),
		ClientID:     getenv("OIDC_CLIENT_ID"),
		ClientSecret: getenv("OIDC_CLIENT_SECRET"),
		RedirectURL:  getenv("OIDC_REDIRECT_URL"),
		PublicOrigin: getenv("PUBLIC_ORIGIN"),
		RequiredACR:  getenv("OIDC_REQUIRED_ACR"),
		StepUpACR:    getenv("OIDC_STEPUP_ACR"),
	}
	switch getenv("EMAIL_CODE_REQUIRED") {
	case "", "false":
	case "true":
		c.EmailCodeRequired = true
	default:
		errs = append(errs, errors.New("EMAIL_CODE_REQUIRED must be true or false"))
	}
	switch v := getenv("OIDC_STEPUP_REQUIRE_2FA"); v {
	case "", "false":
	case "true":
		c.StepUpRequiresTwoFactor = true
	default:
		errs = append(errs, errors.New("OIDC_STEPUP_REQUIRE_2FA must be true or false"))
	}
	var err error
	c.TwoFactorSetupParams, err = idpParams(getenv, "OIDC_2FA_SETUP_PARAMS")
	errs = append(errs, err)
	c.AccountActions = map[string]url.Values{}
	for action, name := range map[string]string{"profile": "OIDC_PROFILE_PARAMS", "email": "OIDC_EMAIL_PARAMS", "password": "OIDC_PASSWORD_PARAMS"} {
		v, err := idpParams(getenv, name)
		errs = append(errs, err)
		if v != nil {
			c.AccountActions[action] = v
		}
	}
	if raw := getenv("OIDC_ACCOUNT_SECURITY_URL"); raw != "" {
		_, err := absoluteURL("OIDC_ACCOUNT_SECURITY_URL", raw, env)
		errs = append(errs, err)
		c.AccountSecurityURL = raw
	}
	if raw := getenv("OIDC_PROFILE_API_URL"); raw != "" {
		_, err := absoluteURL("OIDC_PROFILE_API_URL", raw, env)
		errs = append(errs, err)
		c.ProfileAPIURL = raw
	}
	c.TokenKey, c.TokenKeyPrevious = getenv("IDP_TOKEN_KEY"), getenv("IDP_TOKEN_KEY_PREVIOUS")
	errs = append(errs, previousKeyErr("IDP_TOKEN_KEY", c.TokenKey, c.TokenKeyPrevious, env))
	for name, v := range map[string]string{"OIDC_CLIENT_ID": c.ClientID, "OIDC_CLIENT_SECRET": c.ClientSecret} {
		if v == "" {
			errs = append(errs, fmt.Errorf("%s is required", name))
		}
	}
	_, err = absoluteURL("OIDC_ISSUER_URL", c.IssuerURL, env)
	errs = append(errs, err)
	redirect, err := absoluteURL("OIDC_REDIRECT_URL", c.RedirectURL, env)
	errs = append(errs, err)
	origin, err := absoluteURL("PUBLIC_ORIGIN", c.PublicOrigin, env)
	errs = append(errs, err)

	if origin != nil && (origin.Path != "" || origin.RawQuery != "" || origin.Fragment != "") {
		errs = append(errs, errors.New("PUBLIC_ORIGIN must be a bare origin, e.g. https://app.example.com"))
	}
	if origin != nil && redirect != nil && (redirect.Scheme != origin.Scheme || redirect.Host != origin.Host) {
		errs = append(errs, errors.New("OIDC_REDIRECT_URL must be on PUBLIC_ORIGIN (the app proxies its own callback)"))
	}
	if c.RequiredACR != "" && !acrValue.MatchString(c.RequiredACR) {
		errs = append(errs, errors.New("OIDC_REQUIRED_ACR must be one ACR value (letters, digits, and :._-)"))
	}
	if c.StepUpACR != "" && !acrValue.MatchString(c.StepUpACR) {
		errs = append(errs, errors.New("OIDC_STEPUP_ACR must be one ACR value (letters, digits, and :._-)"))
	}
	if !env.LocalOnly() && strings.Contains(c.ClientSecret, localPasswordMarker) {
		errs = append(errs, errors.New("OIDC_CLIENT_SECRET is a local development secret"))
	}
	return c, errors.Join(errs...)
}

// LoadCustomerOIDC is LoadOIDC for customer-api: outside development and test
// OIDC_STEPUP_REQUIRE_2FA must be true, so risky customer actions need 2FA.
func LoadCustomerOIDC(getenv func(string) string, env Env) (OIDC, error) {
	c, err := LoadOIDC(getenv, env)
	if !env.LocalOnly() && !c.StepUpRequiresTwoFactor {
		err = errors.Join(err, errors.New("OIDC_STEPUP_REQUIRE_2FA=true is required for customer sign-in outside development and test"))
	}
	if !env.LocalOnly() && !c.EmailCodeRequired {
		err = errors.Join(err, errors.New("EMAIL_CODE_REQUIRED=true is required for customer sign-in outside development and test"))
	}
	return c, err
}

// LoadStaffOIDC is LoadOIDC for admin-api: OIDC_REQUIRED_ACR is mandatory, so
// a staff session can only come from a sign-in the IdP reports as multi-factor.
func LoadStaffOIDC(getenv func(string) string, env Env) (OIDC, error) {
	c, err := LoadOIDC(getenv, env)
	if c.RequiredACR == "" {
		err = errors.Join(err, errors.New("OIDC_REQUIRED_ACR is required for staff sign-in"))
	}
	return c, err
}

// idpParams reads an optional query string of IdP-specific authorization
// parameters; PatchPilot's own parameters can't be overridden.
func idpParams(getenv func(string) string, name string) (url.Values, error) {
	raw := getenv(name)
	if raw == "" {
		return nil, nil
	}
	v, err := url.ParseQuery(raw)
	for k := range v {
		if reservedAuthParams[k] {
			err = errors.Join(err, fmt.Errorf("may not set %s", k))
		}
	}
	if err != nil || len(v) == 0 {
		return nil, fmt.Errorf("%s must be a query string of IdP parameters, e.g. kc_action=UPDATE_PROFILE: %v", name, err)
	}
	return v, nil
}

// reservedAuthParams are authorization request parameters PatchPilot sets
// itself; setup parameters can't override them.
var reservedAuthParams = map[string]bool{
	"client_id": true, "redirect_uri": true, "response_type": true, "scope": true, "state": true, "nonce": true,
	"code_challenge": true, "code_challenge_method": true, "acr_values": true, "max_age": true, "prompt": true,
}

var acrValue = regexp.MustCompile(`^[A-Za-z0-9:._-]{1,128}$`)

// absoluteURL parses an http(s) URL without credentials; outside development
// and test it must be https.
func absoluteURL(name, raw string, env Env) (*url.URL, error) {
	if raw == "" {
		return nil, fmt.Errorf("%s is required", name)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
		return nil, fmt.Errorf("%s must be an absolute http(s) URL without credentials", name)
	}
	if !env.LocalOnly() && u.Scheme != "https" {
		return nil, fmt.Errorf("%s must use https outside development and test", name)
	}
	return u, nil
}
