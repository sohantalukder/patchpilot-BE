package webhooks

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/url"
	"time"
)

// Timeout bounds one delivery attempt, from dial to the last response byte read.
const Timeout = 10 * time.Second

// ClientConfig shapes the delivery client.
type ClientConfig struct {
	Guard Guard
	// Proxy is WEBHOOK_PROXY_URL, the egress proxy's webhook port (ADR-0024),
	// which re-checks every resolved address. Nil dials directly through the guard.
	Proxy *url.URL
	// RootCAs replaces the system roots; tests only.
	RootCAs *x509.CertPool
}

// NewClient returns the HTTP client for deliveries. It never follows
// redirects (the 3xx is the result), ignores HTTPS_PROXY and the other proxy
// variables, verifies TLS, and checks the dialled address itself when no
// proxy is set.
func NewClient(c ClientConfig) *http.Client {
	d := &net.Dialer{Timeout: 5 * time.Second}
	t := &http.Transport{
		DialContext:            d.DialContext,
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: c.RootCAs},
		TLSHandshakeTimeout:    5 * time.Second,
		ResponseHeaderTimeout:  Timeout,
		MaxResponseHeaderBytes: 16 << 10,
		MaxIdleConns:           20,
		IdleConnTimeout:        30 * time.Second,
		ForceAttemptHTTP2:      true,
	}
	if c.Proxy != nil {
		t.Proxy = http.ProxyURL(c.Proxy)
	} else {
		d.Control = c.Guard.control
	}
	return &http.Client{
		Transport:     t,
		Timeout:       Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
