package cli

import (
	"errors"
	"net"
	"net/url"
	"strings"
)

// checkAPIURL accepts https URLs, and plain http only for loopback hosts
// (local development), so a token is never sent in clear text over a network.
func checkAPIURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("the API URL must be a bare origin such as https://api.example.com")
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if isLoopback(u.Hostname()) {
			return nil
		}
		return errors.New("the API URL must use https (plain http is allowed only for localhost)")
	default:
		return errors.New("the API URL must start with https://")
	}
}

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// mask shows only a token's public prefix, enough to recognise it.
func mask(token string) string {
	if len(token) <= 13 {
		return "ppat_…"
	}
	return token[:13] + "…"
}

// normalizeAPIURL drops a trailing slash.
func normalizeAPIURL(raw string) string { return strings.TrimSuffix(raw, "/") }
