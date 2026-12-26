//go:build integration

package integration

import (
	"context"
	"net/http"
	"testing"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// The IdP owns name, username, email and password; each sign-in refreshes what
// PatchPilot shows, and account changes PatchPilot can't open are refused.
func TestAccountDetailsComeFromTheIdP(t *testing.T) {
	srv := customerServer(t)
	s := signIn(t, srv, "/")
	res, err := sessionClient(srv, customerOrigin, s.Token).GetMe(context.Background(), req(&customerv1.GetMeRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	d := res.Msg.GetData()
	if d.GetUsername() != "dev-customer" || d.GetEmail() != "dev-customer@example.test" {
		t.Fatalf("me = %+v", d)
	}
	if a := d.GetAccount(); a.GetEditProfile() || a.GetChangeEmail() || a.GetChangePassword() {
		t.Fatalf("a server with no account actions configured offers %+v", a)
	}
	for _, q := range []string{"account=password", "account=delete"} {
		if r := get(t, noRedirect, srv.URL+"/v1/auth/login?"+q); r.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", q, r.StatusCode)
		}
	}
}
