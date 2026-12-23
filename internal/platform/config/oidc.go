package config

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// OIDC is one surface's sign-in configuration (ADR-0003).
type OIDC struct {
	IssuerURL    string // OIDC issuer; discovery is fetched from it
	ClientID     string
	ClientSecret string
	RedirectURL  string // the app's callback, e.g. https://app.example.com/api/v1/auth/callback
	PublicOrigin string // the browser-facing app origin; RPC calls must carry it as Origin
}

// LoadOIDC reads OIDC_ISSUER_URL, OIDC_CLIENT_ID, OIDC_CLIENT_SECRET,
// OIDC_REDIRECT_URL and PUBLIC_ORIGIN. Outside development and test every URL
// must be https and the secret must not be a local placeholder.
func LoadOIDC(getenv func(string) string, env Env) (OIDC, error) {
	c := OIDC{
		IssuerURL:    getenv("OIDC_ISSUER_URL"),
		ClientID:     getenv("OIDC_CLIENT_ID"),
		ClientSecret: getenv("OIDC_CLIENT_SECRET"),
		RedirectURL:  getenv("OIDC_REDIRECT_URL"),
		PublicOrigin: getenv("PUBLIC_ORIGIN"),
	}
	var errs []error
	for name, v := range map[string]string{"OIDC_CLIENT_ID": c.ClientID, "OIDC_CLIENT_SECRET": c.ClientSecret} {
		if v == "" {
			errs = append(errs, fmt.Errorf("%s is required", name))
		}
	}
	_, err := absoluteURL("OIDC_ISSUER_URL", c.IssuerURL, env)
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
	if !env.LocalOnly() && strings.Contains(c.ClientSecret, localPasswordMarker) {
		errs = append(errs, errors.New("OIDC_CLIENT_SECRET is a local development secret"))
	}
	return c, errors.Join(errs...)
}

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
