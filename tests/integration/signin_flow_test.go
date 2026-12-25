//go:build integration

package integration

import (
	"context"
	"net/http"
	"testing"

	"connectrpc.com/connect"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

func TestCustomerSignInEndToEnd(t *testing.T) {
	srv := customerServer(t)
	s := signIn(t, srv, "/apps?tab=releases")
	if s.Location != "/apps?tab=releases" {
		t.Fatalf("redirect after sign-in = %q, want the requested path", s.Location)
	}

	me, err := sessionClient(srv, customerOrigin, s.Token).GetMe(context.Background(), connect.NewRequest(&customerv1.GetMeRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if me.Msg.GetData().GetEmail() != "dev-customer@example.test" || me.Msg.GetData().GetDisplayName() != "Dev Customer" || me.Msg.GetData().GetIdentityId() == "" {
		t.Fatalf("GetMe = %+v", me.Msg)
	}
}

func TestSessionCookieIsHostOnlySecureHttpOnlyLax(t *testing.T) {
	c := signIn(t, customerServer(t), "/").Cookie
	if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Domain != "" || c.MaxAge <= 0 {
		t.Fatalf("session cookie attributes = %+v", c)
	}
	if len(c.Value) != 43 {
		t.Fatalf("session token length = %d, want 43 (256 random bits)", len(c.Value))
	}
}

func TestEachSignInIssuesANewSession(t *testing.T) {
	srv := customerServer(t)
	if a, b := signIn(t, srv, "/").Token, signIn(t, srv, "/").Token; a == b {
		t.Fatal("two sign-ins returned the same session token")
	}
}

func TestLogoutRevokesSessionAndClearsCookie(t *testing.T) {
	srv := customerServer(t)
	client := sessionClient(srv, customerOrigin, signIn(t, srv, "/").Token)

	res, err := client.Logout(context.Background(), connect.NewRequest(&customerv1.LogoutRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	cleared := false
	for _, c := range (&http.Response{Header: res.Header()}).Cookies() {
		cleared = cleared || (c.Name == "__Host-pp_session" && c.MaxAge < 0)
	}
	if !cleared {
		t.Fatalf("logout did not clear the cookie: %v", res.Header().Values("Set-Cookie"))
	}

	if _, err := client.GetMe(context.Background(), connect.NewRequest(&customerv1.GetMeRequest{})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("GetMe after logout err = %v, want Unauthenticated", err)
	}
}
