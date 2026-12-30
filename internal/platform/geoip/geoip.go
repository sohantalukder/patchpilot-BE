// Package geoip turns a client address into a country code from a local
// DB-IP Country Lite (or any MaxMind-format country) file, in memory only
// (ADR-0017 amendment 2026-12-30). The address is never stored or logged.
package geoip

import (
	"fmt"
	"net/netip"
	"regexp"

	"github.com/oschwald/maxminddb-golang/v2"
)

var countryCode = regexp.MustCompile(`^[A-Z]{2}$`)

// Countries looks addresses up in an open country file. A nil *Countries
// knows no country, so the lookup can be switched off by not opening one.
type Countries struct {
	db *maxminddb.Reader
}

// Open reads the country file at path.
func Open(path string) (*Countries, error) {
	db, err := maxminddb.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open country file: %w", err)
	}
	return &Countries{db: db}, nil
}

// Country returns the ISO 3166-1 alpha-2 code for addr, or "" when the
// address is private, unknown or the file has no country for it.
func (c *Countries) Country(addr netip.Addr) string {
	if c == nil || !addr.IsValid() || addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsUnspecified() {
		return ""
	}
	var rec struct {
		Country struct {
			ISOCode string `maxminddb:"iso_code"`
		} `maxminddb:"country"`
	}
	if err := c.db.Lookup(addr.Unmap()).Decode(&rec); err != nil || !countryCode.MatchString(rec.Country.ISOCode) {
		return ""
	}
	return rec.Country.ISOCode
}

// Close releases the file.
func (c *Countries) Close() error {
	if c == nil {
		return nil
	}
	return c.db.Close()
}
