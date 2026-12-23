//go:build integration

package integration

import (
	"context"
	"crypto/sha256"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"testing"

	"connectrpc.com/connect"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
	"github.com/sohantalukder/patchpilot/internal/gen/patchpilot/customer/v1/customerv1connect"
	"github.com/sohantalukder/patchpilot/internal/platform/config"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/store/authstore"
	"github.com/sohantalukder/patchpilot/internal/transport/customer"
)

// The customer app origin registered in the local Keycloak realm.
const customerOrigin = "http://127.0.0.1:3000"

// customerServer serves the real customer surface: pp_customer_api role,
// real Keycloak, real session store.
func customerServer(t *testing.T) *httptest.Server {
	t.Helper()
	cfg, err := config.LoadOIDC(func(k string) string {
		return map[string]string{
			"OIDC_ISSUER_URL":    idpURL(t) + "/realms/" + customerRealm,
			"OIDC_CLIENT_ID":     customerApp,
			"OIDC_CLIENT_SECRET": customerApp + "-local-dev-only",
			"OIDC_REDIRECT_URL":  customerCB,
			"PUBLIC_ORIGIN":      customerOrigin,
		}[k]
	}, config.Test)
	if err != nil {
		t.Fatal(err)
	}
	p := pool(t, customerURL)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	auth := identity.NewService(authstore.New(p), identity.NewOIDCProvider(cfg), identity.DefaultTimeouts)
	r := httpx.NewRouter(log)
	customer.Mount(r, customer.Deps{Health: httpx.Health{Log: log, Ready: p}, Auth: auth, PublicOrigin: customerOrigin})
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv
}

var loginFormAction = regexp.MustCompile(`<form[^>]*id="kc-form-login"[^>]*action="([^"]+)"`)

// signedInResult is what a completed sign-in produced.
type signedInResult struct {
	Token         string
	Cookie        *http.Cookie
	Location      string // where the API redirected after the callback
	CallbackQuery string // the IdP's callback query, for replay tests
}

// signIn performs a real browser-style sign-in against Keycloak.
func signIn(t *testing.T, srv *httptest.Server, returnTo string) signedInResult {
	t.Helper()
	res := get(t, noRedirect, srv.URL+"/v1/auth/login?returnTo="+url.QueryEscape(returnTo))
	if res.StatusCode != http.StatusFound {
		t.Fatalf("login = %d, want 302", res.StatusCode)
	}

	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar, CheckRedirect: noRedirect.CheckRedirect}
	page := get(t, browser, res.Header.Get("Location"))
	body, _ := io.ReadAll(page.Body)
	m := loginFormAction.FindSubmatch(body)
	if page.StatusCode != http.StatusOK || m == nil {
		t.Fatalf("Keycloak login page = %d, form found %v", page.StatusCode, m != nil)
	}
	posted, err := browser.PostForm(html.UnescapeString(string(m[1])), url.Values{
		"username": {"dev-customer"}, "password": {"dev-customer-local-dev-only"}, "credentialId": {""},
	})
	if err != nil {
		t.Fatal(err)
	}
	posted.Body.Close()
	cb, err := url.Parse(posted.Header.Get("Location"))
	if posted.StatusCode != http.StatusFound || err != nil || cb.Query().Get("code") == "" {
		t.Fatalf("Keycloak did not redirect to the callback with a code: %d %q", posted.StatusCode, posted.Header.Get("Location"))
	}

	done := get(t, noRedirect, srv.URL+"/v1/auth/callback?"+cb.RawQuery)
	if done.StatusCode != http.StatusFound {
		t.Fatalf("callback = %d, want 302", done.StatusCode)
	}
	for _, c := range done.Cookies() {
		if c.Name == "__Host-pp_session" {
			return signedInResult{Token: c.Value, Cookie: c, Location: done.Header.Get("Location"), CallbackQuery: cb.RawQuery}
		}
	}
	t.Fatal("callback set no session cookie")
	return signedInResult{}
}

func get(t *testing.T, c *http.Client, u string) *http.Response {
	t.Helper()
	res, err := c.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

// sessionClient calls SessionService like the dashboard does: Origin and cookie.
func sessionClient(srv *httptest.Server, origin, token string) customerv1connect.SessionServiceClient {
	headers := connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if origin != "" {
				req.Header().Set("Origin", origin)
			}
			if token != "" {
				req.Header().Set("Cookie", "__Host-pp_session="+token)
			}
			return next(ctx, req)
		}
	})
	return customerv1connect.NewSessionServiceClient(srv.Client(), srv.URL, connect.WithProtoJSON(), connect.WithInterceptors(headers))
}

func tokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
