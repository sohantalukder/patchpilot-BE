//go:build integration

package integration

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
)

// Local Keycloak realms from infra/docker/keycloak (ADR-0003).
const (
	idpURLEnv     = "PP_TEST_IDP_URL"
	customerRealm = "patchpilot-customer"
	staffRealm    = "patchpilot-staff"
	customerApp   = "patchpilot-customer-api"
	customerCB    = "http://127.0.0.1:3000/api/v1/auth/callback"
	// RFC 7636 appendix B example verifier's S256 challenge.
	pkceChallenge = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
)

func idpURL(t *testing.T) string {
	t.Helper()
	u := os.Getenv(idpURLEnv)
	if u == "" {
		t.Fatalf("%s not set; run `make integration`", idpURLEnv)
	}
	return u
}

// noRedirect returns redirects as responses so tests can inspect where the IdP sends the browser.
var noRedirect = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func authorize(t *testing.T, realm string, params url.Values) *http.Response {
	t.Helper()
	res, err := noRedirect.Get(idpURL(t) + "/realms/" + realm + "/protocol/openid-connect/auth?" + params.Encode())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res
}

func validAuthParams() url.Values {
	return url.Values{
		"response_type":         {"code"},
		"scope":                 {"openid"},
		"state":                 {"s"},
		"nonce":                 {"n"},
		"client_id":             {customerApp},
		"redirect_uri":          {customerCB},
		"code_challenge":        {pkceChallenge},
		"code_challenge_method": {"S256"},
	}
}

func TestRealmsHaveSeparateIssuers(t *testing.T) {
	issuers := map[string]string{}
	for _, realm := range []string{customerRealm, staffRealm} {
		res, err := http.Get(idpURL(t) + "/realms/" + realm + "/.well-known/openid-configuration")
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Issuer string `json:"issuer"`
		}
		err = json.NewDecoder(res.Body).Decode(&doc)
		res.Body.Close()
		if err != nil || res.StatusCode != http.StatusOK {
			t.Fatalf("%s discovery: status %d, err %v", realm, res.StatusCode, err)
		}
		issuers[realm] = doc.Issuer
	}
	if issuers[customerRealm] != idpURL(t)+"/realms/"+customerRealm || issuers[customerRealm] == issuers[staffRealm] {
		t.Fatalf("issuers = %v; want distinct per-realm issuers", issuers)
	}
}

func TestAuthorizationCodeWithPKCEIsAccepted(t *testing.T) {
	if res := authorize(t, customerRealm, validAuthParams()); res.StatusCode != http.StatusOK {
		t.Fatalf("valid authorization request = %d, want the login page (200)", res.StatusCode)
	}
}

func TestCustomerClientDoesNotExistInStaffRealm(t *testing.T) {
	if res := authorize(t, staffRealm, validAuthParams()); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("customer client in staff realm = %d, want 400", res.StatusCode)
	}
}

func TestForeignRedirectURIIsRefused(t *testing.T) {
	p := validAuthParams()
	p.Set("redirect_uri", "https://evil.example/callback")
	if res := authorize(t, customerRealm, p); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("foreign redirect_uri = %d, want 400 without redirecting", res.StatusCode)
	}
}

func TestAuthorizationErrorsComeBackToTheRegisteredCallback(t *testing.T) {
	cases := map[string]func(url.Values){
		"missing PKCE":    func(p url.Values) { p.Del("code_challenge"); p.Del("code_challenge_method") },
		"plain PKCE":      func(p url.Values) { p.Set("code_challenge_method", "plain") },
		"implicit flow":   func(p url.Values) { p.Set("response_type", "token") },
		"hybrid id_token": func(p url.Values) { p.Set("response_type", "code id_token") },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			p := validAuthParams()
			mutate(p)
			res := authorize(t, customerRealm, p)
			loc := res.Header.Get("Location")
			if res.StatusCode != http.StatusFound || !strings.HasPrefix(loc, customerCB) || !strings.Contains(loc, "error=") {
				t.Fatalf("status %d, Location %q; want a redirect to the callback carrying an error", res.StatusCode, loc)
			}
		})
	}
}

func TestPasswordGrantIsDisabled(t *testing.T) {
	form := url.Values{
		"grant_type":    {"password"},
		"client_id":     {customerApp},
		"client_secret": {customerApp + "-local-dev-only"},
		"username":      {"dev-customer"},
		"password":      {"dev-customer-local-dev-only"},
	}
	res, err := http.PostForm(idpURL(t)+"/realms/"+customerRealm+"/protocol/openid-connect/token", form)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var body struct {
		Error       string `json:"error"`
		AccessToken string `json:"access_token"`
	}
	_ = json.NewDecoder(res.Body).Decode(&body)
	if res.StatusCode != http.StatusBadRequest || body.Error != "unauthorized_client" || body.AccessToken != "" {
		t.Fatalf("password grant = %d %+v; want 400 unauthorized_client and no token", res.StatusCode, body)
	}
}
