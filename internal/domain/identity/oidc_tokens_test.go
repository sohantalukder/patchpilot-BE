package identity

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
)

func TestExchangeRejectsForgedSignature(t *testing.T) {
	idp := newFakeIdP(t)
	rogue, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	idp.signAlg, idp.signKey = jose.RS256, rogue
	if _, err := idp.provider().Exchange(context.Background(), "code", "v", "n1"); !errors.Is(err, ErrInvalidLogin) {
		t.Fatalf("err = %v, want ErrInvalidLogin for a token signed by another key", err)
	}
}

func TestExchangeRejectsHMACSignedToken(t *testing.T) {
	idp := newFakeIdP(t)
	idp.signAlg, idp.signKey = jose.HS256, []byte("a-shared-secret-of-at-least-32-bytes!!")
	if _, err := idp.provider().Exchange(context.Background(), "code", "v", "n1"); !errors.Is(err, ErrInvalidLogin) {
		t.Fatalf("err = %v, want ErrInvalidLogin for HS256", err)
	}
}

func TestExchangeRejectsExpiredToken(t *testing.T) {
	idp := newFakeIdP(t)
	idp.claims["exp"] = time.Now().Add(-time.Minute).Unix()
	if _, err := idp.provider().Exchange(context.Background(), "code", "v", "n1"); !errors.Is(err, ErrInvalidLogin) {
		t.Fatalf("err = %v, want ErrInvalidLogin for an expired token", err)
	}
}

func TestExchangeRejectsWrongIssuer(t *testing.T) {
	idp := newFakeIdP(t)
	idp.claims["iss"] = "https://idp.attacker.test"
	if _, err := idp.provider().Exchange(context.Background(), "code", "v", "n1"); !errors.Is(err, ErrInvalidLogin) {
		t.Fatalf("err = %v, want ErrInvalidLogin for another issuer", err)
	}
}
