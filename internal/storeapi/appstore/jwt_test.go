package appstore_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"github.com/sohantalukder/patchpilot/internal/storeapi/appstore"
	"github.com/sohantalukder/patchpilot/internal/storeapi/storetest"
)

func TestTokenClaimsAndSignature(t *testing.T) {
	p8, key := storetest.P8(t)
	now := time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)
	raw, err := appstore.TokenForTest(appstore.Must(appstore.New("issuer-1", "KEY1", p8)), now)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := jwt.ParseSigned(raw, []jose.SignatureAlgorithm{jose.ES256})
	if err != nil {
		t.Fatal(err)
	}
	h := tok.Headers[0]
	if h.Algorithm != "ES256" || h.KeyID != "KEY1" || h.ExtraHeaders["typ"] != "JWT" {
		t.Fatalf("header %+v", h)
	}
	var c jwt.Claims
	if err := tok.Claims(&key.PublicKey, &c); err != nil {
		t.Fatalf("signature: %v", err)
	}
	if err := c.ValidateWithLeeway(jwt.Expected{Issuer: "issuer-1", AnyAudience: jwt.Audience{"appstoreconnect-v1"}, Time: now}, 0); err != nil {
		t.Fatal(err)
	}
	if !c.IssuedAt.Time().Equal(now) || c.Expiry.Time().Sub(now) != 15*time.Minute {
		t.Fatalf("iat %v exp %v", c.IssuedAt.Time(), c.Expiry.Time())
	}
	_, other := storetest.P8(t)
	if tok.Claims(&other.PublicKey, &c) == nil {
		t.Fatal("another key verified the token")
	}
}

func TestNewRefusesBadKeys(t *testing.T) {
	p8, _ := storetest.P8(t)
	rsaFile := storetest.ServiceAccountJSON(t)
	for name, tc := range map[string]struct {
		issuer, kid string
		p8          []byte
	}{
		"no issuer":       {"", "K", p8},
		"no key ID":       {"I", "", p8},
		"not PEM":         {"I", "K", []byte("not a key")},
		"wrong PEM type":  {"I", "K", []byte(strings.Replace(string(p8), "PRIVATE KEY", "EC PRIVATE KEY", 2))},
		"a Play key file": {"I", "K", rsaFile},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := appstore.New(tc.issuer, tc.kid, tc.p8)
			if !errors.Is(err, appstore.ErrBadCredential) {
				t.Fatalf("err = %v", err)
			}
			if strings.Contains(err.Error(), "BEGIN") {
				t.Fatalf("error quotes the key: %v", err)
			}
		})
	}
}
