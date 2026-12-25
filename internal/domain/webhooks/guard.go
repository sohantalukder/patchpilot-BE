package webhooks

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"syscall"
)

// ErrURL means an endpoint URL is refused; the message says why and is safe to show.
var ErrURL = errors.New("webhook URL refused")

// ErrBlockedAddress means a connection would have gone to a non-public address.
var ErrBlockedAddress = errors.New("refused to connect to a private, loopback, link-local or reserved address")

// blocked holds every range that is not a public unicast destination: RFC
// 6890 special-purpose, private, shared (CGNAT), loopback, link-local (cloud
// metadata), documentation, benchmarking, multicast and reserved, and the
// IPv6 ranges that embed or translate to IPv4 (NAT64, 6to4, Teredo).
var blocked = func() []netip.Prefix {
	var out []netip.Prefix
	for _, s := range []string{
		"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12",
		"192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192.168.0.0/16", "198.18.0.0/15", "198.51.100.0/24",
		"203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
		"::/96", "64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001::/23", "2001:db8::/32", "2002::/16",
		"3fff::/20", "5f00::/16", "fc00::/7", "fe80::/10", "fec0::/10", "ff00::/8",
	} {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}()

// Blocked reports whether ip is anything but a public unicast address.
// IPv4-mapped IPv6 addresses are checked as the IPv4 address they carry.
func Blocked(ip netip.Addr) bool {
	ip = ip.WithZone("").Unmap()
	if !ip.IsValid() {
		return true
	}
	for _, p := range blocked {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// Guard decides where alert webhooks may go. The zero value is the
// production rule; AllowLoopback is honoured only in the test environment
// (config.LoadWebhooks) so integration tests can reach an httptest server.
type Guard struct {
	AllowLoopback bool
}

func (g Guard) blocked(ip netip.Addr) bool {
	if g.AllowLoopback && ip.WithZone("").Unmap().IsLoopback() {
		return false
	}
	return Blocked(ip)
}

var hostLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Name suffixes that only ever resolve inside a network.
var internalSuffixes = []string{".localhost", ".local", ".internal", ".lan", ".home.arpa", ".intranet", ".corp"}

// CheckURL accepts an https URL on port 443 whose host is a public address
// or a multi-label DNS name. It runs on create and again before every send;
// the dialer (or the egress proxy) checks the address actually used.
func (g Guard) CheckURL(raw string) (*url.URL, error) {
	refuse := func(why string) (*url.URL, error) { return nil, fmt.Errorf("%w: %s", ErrURL, why) }
	if len(raw) > 2000 {
		return refuse("it is longer than 2000 characters")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.Opaque != "" {
		return refuse("use an https:// URL")
	}
	if u.User != nil {
		return refuse("leave the user name and password out of the URL")
	}
	host := strings.ToLower(u.Hostname())
	ip, ipErr := netip.ParseAddr(host)
	testServer := g.AllowLoopback && ipErr == nil && ip.WithZone("").Unmap().IsLoopback()
	if p := u.Port(); p != "" && p != "443" && !testServer {
		return refuse("use port 443")
	}
	if ipErr == nil {
		if g.blocked(ip) {
			return refuse("it points to a private, loopback, link-local or reserved address")
		}
		return u, nil
	}
	host = strings.TrimSuffix(host, ".")
	labels := strings.Split(host, ".")
	last := labels[len(labels)-1]
	// Some resolvers read 2130706433, 0x7f.1 or 127.1 as addresses; a real name never ends in a number.
	if strings.Trim(last, "0123456789") == "" || strings.HasPrefix(last, "0x") {
		return refuse("write an address in its usual form, or use a host name")
	}
	if len(labels) < 2 || host == "localhost" {
		return refuse("use a public host name")
	}
	for _, s := range internalSuffixes {
		if strings.HasSuffix(host, s) {
			return refuse("use a public host name")
		}
	}
	for _, l := range labels {
		if !hostLabel.MatchString(l) {
			return refuse("the host name has characters a DNS name can't have")
		}
	}
	return u, nil
}

// control runs before each connection the dialer opens, with the address it
// resolved, so a name that resolves (or later re-resolves) to a private
// address is refused at connect time.
func (g Guard) control(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrBlockedAddress, address)
	}
	if g.blocked(ap.Addr()) {
		return fmt.Errorf("%w (%s)", ErrBlockedAddress, ap.Addr())
	}
	return nil
}
