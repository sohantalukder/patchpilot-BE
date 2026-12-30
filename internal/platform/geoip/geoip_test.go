package geoip

import (
	"net/netip"
	"os"
	"testing"
)

func TestNoFileKnowsNoCountry(t *testing.T) {
	var c *Countries
	if got := c.Country(netip.MustParseAddr("8.8.8.8")); got != "" {
		t.Fatalf("nil lookup = %q, want empty", got)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Open("does-not-exist.mmdb"); err == nil {
		t.Fatal("opening a missing file succeeded")
	}
}

// TestCountryFile runs against a real country file when GEOIP_TEST_FILE names one
// (DB-IP Country Lite, downloaded by the operator; not committed).
func TestCountryFile(t *testing.T) {
	path := os.Getenv("GEOIP_TEST_FILE")
	if path == "" {
		t.Skip("GEOIP_TEST_FILE not set")
	}
	c, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for addr, want := range map[string]string{
		"8.8.8.8":        "US",
		"::ffff:8.8.8.8": "US",
		"10.1.2.3":       "",
		"127.0.0.1":      "",
	} {
		if got := c.Country(netip.MustParseAddr(addr)); got != want {
			t.Errorf("Country(%s) = %q, want %q", addr, got, want)
		}
	}
	if got := c.Country(netip.MustParseAddr("2001:4860:4860::8888")); !countryCode.MatchString(got) {
		t.Errorf("an IPv6 address got %q, want a country code", got)
	}
}
