package identity

import (
	"context"
	"errors"
	"net/url"
	"testing"
)

func TestAuthCodeURLCarriesStateNonceAndS256(t *testing.T) {
	idp := newFakeIdP(t)
	raw, err := idp.provider().AuthCodeURL(context.Background(), "st", "nn", "verifier-verifier-verifier-verifier-verifier", LoginNormal)
	if err != nil {
		t.Fatal(err)
	}
	q, _ := url.Parse(raw)
	p := q.Query()
	if p.Get("state") != "st" || p.Get("nonce") != "nn" || p.Get("code_challenge_method") != "S256" || p.Get("code_challenge") == "" {
		t.Fatalf("authorization URL missing state, nonce or PKCE S256: %s", raw)
	}
	if p.Get("code_challenge") == "verifier-verifier-verifier-verifier-verifier" {
		t.Fatal("verifier leaked into the URL instead of its challenge")
	}
}

func TestExchangeReturnsVerifiedClaimsAndSendsVerifier(t *testing.T) {
	idp := newFakeIdP(t)
	c, err := idp.provider().Exchange(context.Background(), "code", "the-verifier", "n1")
	if err != nil {
		t.Fatal(err)
	}
	if c.Issuer != idp.srv.URL || c.Subject != "user-1" || c.Email != "dev@example.test" || c.Name != "Dev Customer" {
		t.Fatalf("claims = %+v", c)
	}
	if got := idp.verifier.Load(); got != "the-verifier" {
		t.Fatalf("token endpoint received code_verifier %v", got)
	}
}

func TestExchangeRejectsNonceMismatch(t *testing.T) {
	idp := newFakeIdP(t)
	idp.claims["nonce"] = "someone-elses"
	if _, err := idp.provider().Exchange(context.Background(), "code", "v", "n1"); !errors.Is(err, ErrInvalidLogin) {
		t.Fatalf("err = %v, want ErrInvalidLogin", err)
	}
}

func TestExchangeRejectsWrongAudience(t *testing.T) {
	idp := newFakeIdP(t)
	idp.claims["aud"] = "another-client"
	if _, err := idp.provider().Exchange(context.Background(), "code", "v", "n1"); !errors.Is(err, ErrInvalidLogin) {
		t.Fatalf("err = %v, want ErrInvalidLogin", err)
	}
}

func TestExchangeDropsUnverifiedEmail(t *testing.T) {
	idp := newFakeIdP(t)
	idp.claims["email_verified"] = false
	c, err := idp.provider().Exchange(context.Background(), "code", "v", "n1")
	if err != nil || c.Email != "" {
		t.Fatalf("claims = %+v, err %v; unverified email must not be kept", c, err)
	}
}

func TestDiscoveryFailureIsUnavailableThenRetried(t *testing.T) {
	idp := newFakeIdP(t)
	idp.down.Store(true)
	p := idp.provider()
	if _, err := p.AuthCodeURL(context.Background(), "s", "n", "v", LoginNormal); !errors.Is(err, ErrProviderUnavailable) {
		t.Fatalf("err = %v, want ErrProviderUnavailable", err)
	}
	idp.down.Store(false)
	if _, err := p.AuthCodeURL(context.Background(), "s", "n", "v", LoginNormal); err != nil {
		t.Fatalf("after the IdP recovered: %v", err)
	}
}

func TestRequiredACRIsRequestedAndEnforced(t *testing.T) {
	idp := newFakeIdP(t)
	p := idp.provider()
	p.cfg.RequiredACR = "mfa"

	raw, err := p.AuthCodeURL(context.Background(), "s", "n", "v", LoginNormal)
	if err != nil {
		t.Fatal(err)
	}
	if u, _ := url.Parse(raw); u.Query().Get("acr_values") != "mfa" {
		t.Fatalf("authorization URL does not request acr_values=mfa: %s", raw)
	}

	for name, acr := range map[string]any{"missing": nil, "password only": "pwd", "wrong type": 2, "prefix": "mfa-not"} {
		t.Run(name, func(t *testing.T) {
			if acr == nil {
				delete(idp.claims, "acr")
			} else {
				idp.claims["acr"] = acr
			}
			if _, err := p.Exchange(context.Background(), "code", "v", "n1"); !errors.Is(err, ErrInvalidLogin) {
				t.Fatalf("acr %v: err = %v, want ErrInvalidLogin", acr, err)
			}
		})
	}

	idp.claims["acr"] = "mfa"
	if _, err := p.Exchange(context.Background(), "code", "v", "n1"); err != nil {
		t.Fatalf("acr mfa: %v", err)
	}
}

func TestNoRequiredACRIgnoresACR(t *testing.T) {
	idp := newFakeIdP(t)
	idp.claims["acr"] = "0"
	raw, _ := idp.provider().AuthCodeURL(context.Background(), "s", "n", "v", LoginNormal)
	if u, _ := url.Parse(raw); u.Query().Has("acr_values") {
		t.Fatalf("customer authorization URL must not request acr_values: %s", raw)
	}
	if _, err := idp.provider().Exchange(context.Background(), "code", "v", "n1"); err != nil {
		t.Fatal(err)
	}
}

func TestReauthForcesFreshAuthentication(t *testing.T) {
	idp := newFakeIdP(t)
	raw, err := idp.provider().AuthCodeURL(context.Background(), "s", "n", "v", LoginReauth)
	if err != nil {
		t.Fatal(err)
	}
	q, _ := url.Parse(raw)
	if q.Query().Get("max_age") != "0" || q.Query().Get("prompt") != "login" {
		t.Fatalf("reauth URL lacks max_age=0 and prompt=login: %s", raw)
	}
}

func TestExchangeReadsAuthTime(t *testing.T) {
	idp := newFakeIdP(t)
	idp.claims["auth_time"] = 1798000000
	c, err := idp.provider().Exchange(context.Background(), "code", "v", "n1")
	if err != nil || c.AuthTime.Unix() != 1798000000 {
		t.Fatalf("auth time = %v, err %v", c.AuthTime, err)
	}
	delete(idp.claims, "auth_time")
	if c, _ := idp.provider().Exchange(context.Background(), "code", "v", "n1"); !c.AuthTime.IsZero() {
		t.Fatalf("missing auth_time = %v, want zero", c.AuthTime)
	}
}
