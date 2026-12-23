package identity

import (
	"net/url"
	"strings"
)

const maxReturnTo = 2048

// SafeReturnTo keeps a post-login destination only if it is a path on the
// app's own origin; anything else (other hosts, scheme-relative "//host",
// backslashes, control characters) becomes "/". This prevents open redirects.
func SafeReturnTo(raw string) string {
	if raw == "" || len(raw) > maxReturnTo || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") || strings.ContainsAny(raw, "\\") {
		return "/"
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			return "/"
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil {
		return "/"
	}
	return raw
}
