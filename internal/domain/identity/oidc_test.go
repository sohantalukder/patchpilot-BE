package identity

import (
	"context"
	"errors"
	"net/url"
	"testing"
)

func TestAuthCodeURLCarriesStateNonceAndS256(t *testing.T) {
	idp := newFakeIdP(t)
	raw, err := idp.provider().AuthCodeURL(context.Background(), "st", "nn", "verifier-verifier-verifier-verifier-verifier")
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
	if _, err := p.AuthCodeURL(context.Background(), "s", "n", "v"); !errors.Is(err, ErrProviderUnavailable) {
		t.Fatalf("err = %v, want ErrProviderUnavailable", err)
	}
	idp.down.Store(false)
	if _, err := p.AuthCodeURL(context.Background(), "s", "n", "v"); err != nil {
		t.Fatalf("after the IdP recovered: %v", err)
	}
}
