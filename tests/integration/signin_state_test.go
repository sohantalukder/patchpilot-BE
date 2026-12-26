//go:build integration

package integration

import (
	"context"
	"errors"
	"net/url"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
	"github.com/sohantalukder/patchpilot/internal/store/authstore"
)

// acceptAnyCode is a provider that accepts every code, so these tests prove
// our own state handling rather than the IdP's single-use authorization codes.
type acceptAnyCode struct{}

func (acceptAnyCode) AuthCodeURL(_ context.Context, state, _, _ string, _ identity.LoginMode) (string, error) {
	return "https://idp.invalid/auth?state=" + url.QueryEscape(state), nil
}

func (acceptAnyCode) Exchange(context.Context, string, string, string) (identity.Claims, error) {
	return identity.Claims{Issuer: "https://idp.invalid", Subject: "state-test-user"}, nil
}

func (acceptAnyCode) VerifyLogoutToken(context.Context, string) (string, string, error) {
	return "", "", identity.ErrInvalidLogout
}

func startFlow(t *testing.T, svc *identity.Service) string {
	t.Helper()
	authURL, _, err := svc.StartLogin(context.Background(), "/", identity.LoginNormal)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(authURL)
	return u.Query().Get("state")
}

func TestLoginStateIsSingleUseEvenWithFreshCodes(t *testing.T) {
	svc := identity.NewService(authstore.NewIdentityStore(pool(t, customerURL)), acceptAnyCode{}, identity.CustomerTimeouts)
	state := startFlow(t, svc)

	if _, err := svc.CompleteLogin(context.Background(), identity.Callback{State: state, Code: "code-1", BoundState: state}); err != nil {
		t.Fatalf("first use: %v", err)
	}
	if _, err := svc.CompleteLogin(context.Background(), identity.Callback{State: state, Code: "code-2", BoundState: state}); !errors.Is(err, identity.ErrInvalidLogin) {
		t.Fatalf("second use of the same state: err = %v, want ErrInvalidLogin", err)
	}
}

func TestExpiredLoginFlowIsRejected(t *testing.T) {
	svc := identity.NewService(authstore.NewIdentityStore(pool(t, customerURL)), acceptAnyCode{}, identity.CustomerTimeouts)
	state := startFlow(t, svc)
	_, err := pool(t, ownerURL).Exec(context.Background(),
		"UPDATE auth.login_flows SET expires_at = now() - interval '1 second' WHERE state_hash = $1", tokenHash(state))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CompleteLogin(context.Background(), identity.Callback{State: state, Code: "code", BoundState: state}); !errors.Is(err, identity.ErrInvalidLogin) {
		t.Fatalf("expired flow: err = %v, want ErrInvalidLogin", err)
	}
}
