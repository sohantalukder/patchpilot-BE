//go:build integration

package integration

import (
	"context"
	"net/http"
	"testing"

	"connectrpc.com/connect"

	adminv1 "github.com/sohantalukder/patchpilot/internal/gen/admin/v1"
)

// One staff sign-in covers the happy path end to end: each real sign-in costs
// a TOTP step, and the realm refuses reused codes.
func TestStaffSignInEndToEnd(t *testing.T) {
	ctx := context.Background()
	srv := staffServer(t, "mfa")
	s := signInAs(t, srv, "/support?q=1", staffAccount)
	if s.Location != "/support?q=1" {
		t.Fatalf("redirect after sign-in = %q, want the requested path", s.Location)
	}

	c := s.Cookie
	if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" || c.Domain != "" || len(c.Value) != 43 {
		t.Fatalf("staff cookie attributes = %+v; want __Host- Secure HttpOnly Strict with a 256-bit token", c)
	}
	if c.MaxAge <= 0 || c.MaxAge > 8*3600 {
		t.Fatalf("staff cookie Max-Age = %d, want at most the 8 h absolute staff limit", c.MaxAge)
	}

	var stored int
	if err := pool(t, ownerURL).QueryRow(ctx, "SELECT count(*) FROM staff.sessions WHERE token_hash = $1 AND absolute_expires_at <= now() + interval '8 hours' AND idle_expires_at <= now() + interval '15 minutes' AND auth_time > now() - interval '5 minutes'", tokenHash(s.Token)).Scan(&stored); err != nil || stored != 1 {
		t.Fatalf("staff.sessions rows for the token hash with staff limits and a fresh auth_time = %d, err %v", stored, err)
	}

	client := staffClient(srv, staffOrigin, staffAccount.cookie+"="+s.Token)
	me, err := client.GetMe(ctx, connect.NewRequest(&adminv1.GetMeRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if me.Msg.GetData().GetEmail() != "dev-staff@example.test" || me.Msg.GetData().GetIdentityId() == "" {
		t.Fatalf("GetMe = %+v", me.Msg)
	}

	res, err := client.Logout(ctx, connect.NewRequest(&adminv1.LogoutRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	cleared := false
	for _, ck := range (&http.Response{Header: res.Header()}).Cookies() {
		cleared = cleared || (ck.Name == staffAccount.cookie && ck.MaxAge < 0 && ck.SameSite == http.SameSiteStrictMode)
	}
	if !cleared {
		t.Fatalf("logout did not clear the staff cookie: %v", res.Header().Values("Set-Cookie"))
	}
	if _, err := client.GetMe(ctx, connect.NewRequest(&adminv1.GetMeRequest{})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("GetMe after logout err = %v, want Unauthenticated", err)
	}
}

// The IdP proves MFA with acr; admin-api checks it itself. A server that
// requires an ACR the realm never issues must refuse the real sign-in.
func TestStaffSignInWithoutTheRequiredACRIsRefused(t *testing.T) {
	srv := staffServer(t, "phishing-resistant")
	cb := idpCallback(t, srv, "/", staffAccount)
	res := get(t, noRedirect, srv.URL+"/v1/auth/callback?"+cb.RawQuery)
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("callback with acr %q = %d, want 400", "mfa", res.StatusCode)
	}
	for _, c := range res.Cookies() {
		if c.Name == staffAccount.cookie {
			t.Fatal("a refused staff sign-in set a session cookie")
		}
	}
}

func TestStaffSessionRPCsRequireTheStaffOrigin(t *testing.T) {
	srv := staffServer(t, "mfa")
	for _, origin := range []string{"", customerOrigin, "https://evil.example"} {
		_, err := staffClient(srv, origin, "").GetMe(context.Background(), connect.NewRequest(&adminv1.GetMeRequest{}))
		if connect.CodeOf(err) != connect.CodePermissionDenied {
			t.Errorf("origin %q: err = %v, want PermissionDenied", origin, err)
		}
	}
}
