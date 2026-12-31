//go:build integration

package integration

import (
	"crypto/sha1"
	"crypto/sha256"
	"hash"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
	"github.com/sohantalukder/patchpilot/internal/platform/config"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/notify"
	"github.com/sohantalukder/patchpilot/internal/platform/opslog"
	"github.com/sohantalukder/patchpilot/internal/platform/ratelimit"
	"github.com/sohantalukder/patchpilot/internal/store/authstore"
	"github.com/sohantalukder/patchpilot/internal/transport/customer"
)

// The customer app origin registered in the local Keycloak realm.
const customerOrigin = "http://127.0.0.1:3000"

// customerServer serves the real customer surface: pp_customer_api role,
// real Keycloak, real session store.
func customerServer(t *testing.T) *httptest.Server {
	t.Helper()
	return customerServerWith(t, testLimits(t))
}

// customerServerWith serves the customer surface with the given rate limiter.
func customerServerWith(t *testing.T, limits ratelimit.Checker, opts ...func(*identity.Service)) *httptest.Server {
	t.Helper()
	cfg, err := config.LoadOIDC(func(k string) string {
		return map[string]string{
			"OIDC_ISSUER_URL":    idpURL(t) + "/realms/" + customerRealm,
			"OIDC_CLIENT_ID":     customerApp,
			"OIDC_CLIENT_SECRET": customerApp + "-local-dev-only",
			"OIDC_REDIRECT_URL":  customerCB,
			"PUBLIC_ORIGIN":      customerOrigin,
			// Exchanges keep the refresh token; only profileServer stores it.
			"OIDC_PROFILE_API_URL": customerProfileAPI(t),
		}[k]
	}, config.Test)
	if err != nil {
		t.Fatal(err)
	}
	p := pool(t, customerURL)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	auth := identity.NewService(authstore.NewIdentityStore(p), identity.NewOIDCProvider(cfg), identity.CustomerTimeouts)
	for _, o := range opts {
		o(auth)
	}
	sink := testSink(t, customerURL, "customer-api")
	log = slog.New(opslog.Tee(log.Handler(), sink, httpx.RequestID))
	r := httpx.NewRouter(log, sink)
	orgs := tenancy.NewService(p, testStore(t, "pp-customer-api"), inserter(t, p), testPaddle(t))
	orgs.SetMailer(notify.Log{Logger: log})
	orgs.SetWebhooks(testSealer(t), testWebhookGuard(t))
	orgs.SetStoreKeys(testStoreKeys(t))
	orgs.SetMonitorStore(testMonitorReadStore(t))
	customer.Mount(r, customer.Deps{Ops: sink, Health: httpx.Health{Log: log, Ready: p}, Auth: auth, Orgs: orgs, Paddle: testPaddle(t), PublicOrigin: customerOrigin, Limits: limits})
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv
}

// account is a seeded Keycloak user (infra/docker/keycloak).
type account struct {
	username, password string
	totpSecret         string           // raw TOTP secret; empty when the realm asks for no second factor
	totpHash           func() hash.Hash // the realm's TOTP algorithm (staff SHA-256, customer SHA-1)
	cookie             string           // the API session cookie the sign-in should set
}

var customerAccount = account{username: "dev-customer", password: "dev-customer-local-dev-only", cookie: "__Host-pp_session"}

// customer2FAAccount has an authenticator app set up (seeded TOTP, SHA-1).
var customer2FAAccount = account{
	username: "dev-customer-2fa", password: "dev-customer-2fa-local-dev-only", cookie: "__Host-pp_session",
	totpSecret: "patchpilot-customer-totp-local-dev-only", totpHash: sha1.New,
}

var kcForm = regexp.MustCompile(`<form[^>]*id="(kc-form-login|kc-otp-login-form)"[^>]*action="([^"]+)"`)

// signedInResult is what a completed sign-in produced.
type signedInResult struct {
	Token         string
	Cookie        *http.Cookie
	Location      string // where the API redirected after the callback
	CallbackQuery string // the IdP's callback query, for replay tests
}

// signIn performs a real browser-style customer sign-in against Keycloak.
func signIn(t *testing.T, srv *httptest.Server, returnTo string) signedInResult {
	t.Helper()
	return signInAs(t, srv, returnTo, customerAccount)
}

// signInAs starts sign-in at the API, completes Keycloak's password (and,
// when the account has one, TOTP) pages and returns what the callback set.
func signInAs(t *testing.T, srv *httptest.Server, returnTo string, a account) signedInResult {
	t.Helper()
	cb := idpCallback(t, srv, returnTo, a)
	done := cb.finish(t, srv, "")
	if done.StatusCode != http.StatusFound {
		t.Fatalf("callback = %d, want 302", done.StatusCode)
	}
	for _, c := range done.Cookies() {
		if c.Name == a.cookie {
			return signedInResult{Token: c.Value, Cookie: c, Location: done.Header.Get("Location"), CallbackQuery: cb.RawQuery}
		}
	}
	t.Fatalf("callback set no %s cookie", a.cookie)
	return signedInResult{}
}

// pendingLogin is a sign-in the IdP has finished: its callback URL and the
// login binding cookie the API set on the browser that started it.
type pendingLogin struct {
	*url.URL
	Login *http.Cookie
}

// finish delivers the callback like the starting browser would: with the login
// cookie and, when session is not "", the session cookie it already holds.
func (p pendingLogin) finish(t *testing.T, srv *httptest.Server, session string) *http.Response {
	t.Helper()
	return callbackWith(t, srv, p.RawQuery, p.Login, session)
}

// callbackWith calls the callback with the given query, login cookie (may be nil) and session cookie value.
func callbackWith(t *testing.T, srv *httptest.Server, query string, login *http.Cookie, session string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/v1/auth/callback?"+query, nil)
	if login != nil {
		req.AddCookie(login)
	}
	if session != "" {
		req.AddCookie(&http.Cookie{Name: strings.TrimSuffix(login.Name, "_login"), Value: session})
	}
	res, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

// loginCookie returns the login binding cookie a /v1/auth/login response set.
func loginCookie(t *testing.T, res *http.Response) *http.Cookie {
	t.Helper()
	for _, c := range res.Cookies() {
		if strings.HasSuffix(c.Name, "_login") && c.Value != "" {
			return c
		}
	}
	t.Fatalf("login response set no login binding cookie: %v", res.Header.Values("Set-Cookie"))
	return nil
}

// idpCallback drives Keycloak from the API's login redirect to the callback URL it issues.
func idpCallback(t *testing.T, srv *httptest.Server, returnTo string, a account) pendingLogin {
	t.Helper()
	res := get(t, noRedirect, srv.URL+"/v1/auth/login?returnTo="+url.QueryEscape(returnTo))
	if res.StatusCode != http.StatusFound {
		t.Fatalf("login = %d, want 302", res.StatusCode)
	}
	login := loginCookie(t, res)
	jar, _ := cookiejar.New(nil)
	browser := &http.Client{Jar: jar, CheckRedirect: noRedirect.CheckRedirect}
	page := get(t, browser, res.Header.Get("Location"))
	otpSent := false
	for range 5 {
		if loc := page.Header.Get("Location"); page.StatusCode == http.StatusFound {
			if u, err := url.Parse(loc); err == nil && u.Query().Get("code") != "" {
				return pendingLogin{URL: u, Login: login}
			}
			page = get(t, browser, loc)
			continue
		}
		body, _ := io.ReadAll(page.Body)
		m := kcForm.FindSubmatch(body)
		if page.StatusCode != http.StatusOK || m == nil {
			t.Fatalf("Keycloak page = %d, no login form", page.StatusCode)
		}
		fields := url.Values{"username": {a.username}, "password": {a.password}, "credentialId": {""}}
		if string(m[1]) == "kc-otp-login-form" && otpSent {
			t.Fatal("Keycloak rejected the one-time code (reused, or the user is locked out after failures)")
		}
		if string(m[1]) == "kc-otp-login-form" {
			otpSent = true
			if a.totpSecret == "" {
				t.Fatal("Keycloak asked for a one-time code but the account has no TOTP secret")
			}
			fields = url.Values{"otp": {nextTOTP(t, a.totpSecret, a.totpHash)}}
		}
		posted, err := browser.PostForm(html.UnescapeString(string(m[2])), fields)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { posted.Body.Close() })
		page = posted
	}
	t.Fatalf("Keycloak did not redirect to the callback with a code (last status %d)", page.StatusCode)
	return pendingLogin{}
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

// sessionClient calls the customer SessionService like the dashboard does: Origin and cookie.
func sessionClient(srv *httptest.Server, origin, token string) customerv1connect.SessionClient {
	cookie := ""
	if token != "" {
		cookie = customerAccount.cookie + "=" + token
	}
	return customerv1connect.NewSessionClient(srv.Client(), srv.URL, connect.WithProtoJSON(), connect.WithInterceptors(withHeaders(origin, cookie)))
}

func tokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// wantProblemPage checks that a failed sign-in sent the browser to the app's
// problem page for reason and set no session cookie.
func wantProblemPage(t *testing.T, what string, res *http.Response, reason string) {
	t.Helper()
	if res.StatusCode != http.StatusFound || res.Header.Get("Location") != "/sign-in/problem?reason="+reason {
		t.Fatalf("%s = %d to %q, want a redirect to the %s problem page", what, res.StatusCode, res.Header.Get("Location"), reason)
	}
	for _, c := range res.Cookies() {
		if (c.Name == customerAccount.cookie || c.Name == staffAccount.cookie) && c.Value != "" {
			t.Fatalf("%s set a session cookie", what)
		}
	}
}
