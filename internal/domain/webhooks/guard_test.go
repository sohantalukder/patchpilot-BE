package webhooks

import (
	"context"
	"crypto/x509"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
)

func TestBlockedAddresses(t *testing.T) {
	for _, s := range []string{
		"0.0.0.0", "10.1.2.3", "100.64.0.1", "127.0.0.1", "127.255.0.9", "169.254.169.254", "172.16.0.1", "172.31.255.255",
		"192.0.0.170", "192.0.2.1", "192.168.1.1", "198.18.0.1", "203.0.113.7", "224.0.0.1", "240.0.0.1", "255.255.255.255",
		"::", "::1", "::ffff:127.0.0.1", "::ffff:10.0.0.1", "::ffff:169.254.169.254", "::127.0.0.1", "64:ff9b::a00:1",
		"2001::1", "2001:db8::1", "2002:a00:1::1", "fc00::1", "fd00:ec2::254", "fe80::1", "fe80::1%en0", "fec0::1", "ff02::1",
	} {
		if !Blocked(netip.MustParseAddr(s)) {
			t.Errorf("%s is not blocked", s)
		}
	}
	for _, s := range []string{"8.8.8.8", "1.1.1.1", "93.184.215.14", "::ffff:8.8.8.8", "2606:4700:4700::1111", "2a00:1450:4001::200e"} {
		if Blocked(netip.MustParseAddr(s)) {
			t.Errorf("%s is blocked", s)
		}
	}
}

func TestCheckURL(t *testing.T) {
	var strict Guard
	for _, raw := range []string{
		"http://hooks.example.com/x", "ftp://hooks.example.com/", "hooks.example.com/x", "https:///x", "https:hooks.example.com",
		"https://user:pass@hooks.example.com/", "https://hooks.example.com:8443/",
		"https://10.0.0.1/", "https://127.0.0.1/", "https://169.254.169.254/latest/meta-data/", "https://[::1]/",
		"https://[::ffff:127.0.0.1]/", "https://[::ffff:a9fe:a9fe]/", "https://[fe80::1%25en0]/", "https://[fd00:ec2::254]/",
		// Forms Go's address parser refuses but some resolvers accept: decimal, hex, octal and short dotted.
		"https://2130706433/", "https://0x7f000001/", "https://017700000001/", "https://0177.0.0.1/", "https://127.1/", "https://0x7f.1/",
		"https://localhost/", "https://api.localhost/", "https://printer.local/", "https://metadata.google.internal/", "https://intranet/",
		"https://hooks_example.com/", "https://" + strings.Repeat("a", 2000) + ".com/",
	} {
		if _, err := strict.CheckURL(raw); !errors.Is(err, ErrURL) {
			t.Errorf("%s: err = %v, want ErrURL", raw, err)
		}
	}
	for _, raw := range []string{"https://hooks.example.com/patchpilot?x=1", "https://hooks.example.com:443/", "https://HOOKS.Example.com./", "https://8.8.8.8/", "https://[2606:4700:4700::1111]/"} {
		if _, err := strict.CheckURL(raw); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
	if _, err := (Guard{AllowLoopback: true}).CheckURL("https://127.0.0.1:8443/"); err != nil {
		t.Errorf("the test guard refused loopback: %v", err)
	}
	for _, raw := range []string{"https://10.0.0.1/", "https://hooks.example.com:8443/"} {
		if _, err := (Guard{AllowLoopback: true}).CheckURL(raw); err == nil {
			t.Errorf("the test guard allowed %s", raw)
		}
	}
}

// The dialer checks the address a name resolved to, so a name pointing at
// loopback (as after DNS rebinding) is refused at connect time even though
// the URL passed CheckURL's syntax rules.
func TestClientRefusesPrivateAddressesAtDial(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { t.Error("the server was reached") }))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	c := NewClient(ClientConfig{RootCAs: pool(srv)})
	for _, target := range []string{srv.URL, "https://localhost:" + u.Port()} {
		req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost, target, nil)
		if _, err := c.Do(req); !errors.Is(err, ErrBlockedAddress) {
			t.Errorf("%s: err = %v, want ErrBlockedAddress", target, err)
		}
	}
}

func TestClientDoesNotFollowRedirects(t *testing.T) {
	reached := false
	other := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer other.Close()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	c := NewClient(ClientConfig{Guard: Guard{AllowLoopback: true}, RootCAs: pool(srv)})
	res, err := c.Post(srv.URL, "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusTemporaryRedirect || reached {
		t.Fatalf("status %d, redirect target reached %v: want the 307 itself", res.StatusCode, reached)
	}
}

func TestClientUsesTheWebhookProxyOnly(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://general-proxy.invalid:3128")
	req := httptest.NewRequest(http.MethodPost, "https://hooks.example.com/", nil)
	direct := NewClient(ClientConfig{}).Transport.(*http.Transport)
	if direct.Proxy != nil {
		t.Fatal("without WEBHOOK_PROXY_URL the client must dial directly, not through HTTPS_PROXY")
	}
	proxy, _ := url.Parse("http://egress:3129")
	got, err := NewClient(ClientConfig{Proxy: proxy}).Transport.(*http.Transport).Proxy(req)
	if err != nil || got.String() != "http://egress:3129" {
		t.Fatalf("proxy = %v %v, want the webhook port", got, err)
	}
}

func pool(srv *httptest.Server) *x509.CertPool {
	p := x509.NewCertPool()
	p.AddCert(srv.Certificate())
	return p
}
