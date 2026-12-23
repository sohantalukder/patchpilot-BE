package ratelimit

import (
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestClientIP(t *testing.T) {
	proxy := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	tests := []struct {
		name, remote, xff, want string
		trusted                 []netip.Prefix
	}{
		{"no proxy configured ignores XFF", "203.0.113.9:1234", "1.2.3.4", "203.0.113.9", nil},
		{"untrusted peer ignores XFF", "203.0.113.9:1234", "1.2.3.4", "203.0.113.9", proxy},
		{"trusted proxy: rightmost untrusted hop", "10.0.0.5:1", "6.6.6.6, 198.51.100.7, 10.0.0.9", "198.51.100.7", proxy},
		{"spoofed left entries are ignored", "10.0.0.5:1", "1.1.1.1, 198.51.100.7", "198.51.100.7", proxy},
		{"garbage XFF falls back to the peer", "10.0.0.5:1", "not-an-ip", "10.0.0.5", proxy},
		{"only proxies: the peer", "10.0.0.5:1", "10.1.1.1", "10.0.0.5", proxy},
		{"IPv4-mapped IPv6 peer", "[::ffff:203.0.113.9]:1", "", "203.0.113.9", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = tt.remote
			if tt.xff != "" {
				r.Header.Set("X-Forwarded-For", tt.xff)
			}
			if got := ClientIP(r, tt.trusted); got != tt.want {
				t.Fatalf("ClientIP = %s, want %s", got, tt.want)
			}
		})
	}
}
