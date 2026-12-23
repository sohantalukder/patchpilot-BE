package config

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strings"
)

// Valkey is the rate-limiter connection (ADR-0006) and the proxies whose
// X-Forwarded-For is believed when keying limits by client address.
type Valkey struct {
	URL            string
	TrustedProxies []netip.Prefix
}

// LoadValkey reads VALKEY_URL (redis:// or rediss://) and the optional
// TRUSTED_PROXIES (comma-separated CIDRs). Outside development and test the
// URL must use TLS (rediss) and must not carry a local placeholder password.
func LoadValkey(getenv func(string) string, env Env) (Valkey, error) {
	v := Valkey{URL: getenv("VALKEY_URL")}
	var errs []error
	u, err := url.Parse(v.URL)
	switch {
	case v.URL == "":
		errs = append(errs, errors.New("VALKEY_URL is required"))
	case err != nil || u.Host == "" || (u.Scheme != "redis" && u.Scheme != "rediss"):
		errs = append(errs, errors.New("VALKEY_URL must be a redis:// or rediss:// URL"))
	case !env.LocalOnly() && u.Scheme != "rediss":
		errs = append(errs, errors.New("VALKEY_URL must use rediss (TLS) outside development and test"))
	case !env.LocalOnly() && strings.Contains(v.URL, localPasswordMarker):
		errs = append(errs, errors.New("VALKEY_URL contains a local development password"))
	}
	for _, raw := range strings.Split(getenv("TRUSTED_PROXIES"), ",") {
		if raw = strings.TrimSpace(raw); raw == "" {
			continue
		}
		p, err := netip.ParsePrefix(raw)
		if err != nil {
			errs = append(errs, fmt.Errorf("TRUSTED_PROXIES: %q is not a CIDR", raw))
			continue
		}
		v.TrustedProxies = append(v.TrustedProxies, p.Masked())
	}
	return v, errors.Join(errs...)
}
