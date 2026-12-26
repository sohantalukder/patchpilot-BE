//go:build integration

package integration

import (
	"context"
	"testing"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// Two-factor status comes from the real IdP: the local customer realm asks for
// a one-time code only from people with an authenticator, and puts the factors
// used in the ID token amr (ADR-0003 amendment, P12).
func TestTwoFactorStatusFollowsWhatTheSignInProved(t *testing.T) {
	srv := customerServer(t)
	for _, c := range []struct {
		a    account
		want bool
	}{{customerAccount, false}, {customer2FAAccount, true}} {
		s := signInAs(t, srv, "/", c.a)
		res, err := sessionClient(srv, customerOrigin, s.Token).GetMe(context.Background(), req(&customerv1.GetMeRequest{}))
		if err != nil {
			t.Fatal(err)
		}
		if got := res.Msg.GetData().GetTwoFactor().GetEnabled(); got != c.want {
			t.Errorf("%s: two-factor enabled = %v, want %v", c.a.username, got, c.want)
		}
	}
}
