package identity

import (
	"context"
	"errors"
	"testing"
	"time"
)

func logoutClaims(idp *fakeIdP) map[string]any {
	return map[string]any{
		"iss": idp.srv.URL, "aud": "customer-api", "sub": "user-1", "iat": time.Now().Unix(), "jti": "j1",
		"events": map[string]any{backchannelLogoutEvent: map[string]any{}},
	}
}

func TestVerifyLogoutTokenAcceptsValidToken(t *testing.T) {
	idp := newFakeIdP(t)
	iss, sub, err := idp.provider().VerifyLogoutToken(context.Background(), idp.signClaims(t, logoutClaims(idp)))
	if err != nil || iss != idp.srv.URL || sub != "user-1" {
		t.Fatalf("got (%q, %q, %v)", iss, sub, err)
	}
}

func TestVerifyLogoutTokenRejects(t *testing.T) {
	cases := map[string]func(c map[string]any){
		"an ID token (nonce, no event)": func(c map[string]any) { c["nonce"] = "n1"; c["events"] = nil },
		"nonce present":                 func(c map[string]any) { c["nonce"] = "n1" },
		"no event":                      func(c map[string]any) { c["events"] = nil },
		"other event":                   func(c map[string]any) { c["events"] = map[string]any{"urn:other": map[string]any{}} },
		"no subject":                    func(c map[string]any) { c["sub"] = nil; c["sid"] = "s1" },
		"old iat":                       func(c map[string]any) { c["iat"] = time.Now().Add(-10 * time.Minute).Unix() },
		"future iat":                    func(c map[string]any) { c["iat"] = time.Now().Add(10 * time.Minute).Unix() },
		"wrong audience":                func(c map[string]any) { c["aud"] = "another-client" },
		"wrong issuer":                  func(c map[string]any) { c["iss"] = "https://idp.attacker.test" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			idp := newFakeIdP(t)
			c := logoutClaims(idp)
			mutate(c)
			if _, _, err := idp.provider().VerifyLogoutToken(context.Background(), idp.signClaims(t, c)); !errors.Is(err, ErrInvalidLogout) {
				t.Fatalf("err = %v, want ErrInvalidLogout", err)
			}
		})
	}
}

func TestVerifyLogoutTokenRejectsGarbage(t *testing.T) {
	idp := newFakeIdP(t)
	if _, _, err := idp.provider().VerifyLogoutToken(context.Background(), "not-a-jwt"); !errors.Is(err, ErrInvalidLogout) {
		t.Fatalf("err = %v, want ErrInvalidLogout", err)
	}
}
