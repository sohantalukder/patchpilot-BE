//go:build integration

package integration

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// signInWithCode signs in customerAccount through Keycloak and the emailed code.
func signInWithCode(t *testing.T, srv *httptest.Server) string {
	t.Helper()
	since := time.Now().Add(-time.Second)
	res := idpCallback(t, srv, "/orgs", customerAccount).finish(t, srv, "")
	var pending *http.Cookie
	for _, c := range res.Cookies() {
		if c.Name == customerAccount.cookie+"_pending" {
			pending = c
		}
	}
	if pending == nil {
		t.Fatalf("callback = %d %s, want a pending sign-in", res.StatusCode, res.Header.Get("Location"))
	}
	code := latestCode(t, customerAccount.username+"@example.test", since)
	ok := emailCodeCall(t, srv, http.MethodPost, "/v1/auth/email-code", customerOrigin, pending, `{"code":"`+code+`"}`)
	for _, c := range ok.Cookies() {
		if c.Name == customerAccount.cookie {
			return c.Value
		}
	}
	t.Fatalf("code = %d, no session", ok.StatusCode)
	return ""
}

// Founder decision 2026-12-26: each person may turn the emailed code off for
// ordinary sign-ins; it stays on by default (ADR-0003 amendment 3e).
func TestAPersonCanTurnTheSignInCodeOff(t *testing.T) {
	ctx := context.Background()
	srv := emailCodeServer(t)
	c := sessionClient(srv, customerOrigin, signInWithCode(t, srv))
	t.Cleanup(func() { _, _ = c.SetSignInCode(ctx, req(&customerv1.SetSignInCodeRequest{On: true})) })

	me, err := c.GetMe(ctx, req(&customerv1.GetMeRequest{}))
	if code := me.Msg.GetData().GetSignInCode(); err != nil || !code.GetAvailable() || !code.GetOn() {
		t.Fatalf("GetMe sign_in_code = %v, %v; want available and on by default", code, err)
	}
	if _, err := c.SetSignInCode(ctx, req(&customerv1.SetSignInCodeRequest{On: false})); err != nil {
		t.Fatalf("turn off right after a code sign-in: %v", err)
	}

	next := signInAs(t, srv, "/orgs", customerAccount)
	if strings.HasPrefix(next.Location, "/sign-in/verify") {
		t.Fatalf("sign-in with the code off went to %s", next.Location)
	}
	c2 := sessionClient(srv, customerOrigin, next.Token)
	if me, _ := c2.GetMe(ctx, req(&customerv1.GetMeRequest{})); me.Msg.GetData().GetSignInCode().GetOn() {
		t.Fatal("GetMe still says the code is on")
	}
	if _, err := c2.SetSignInCode(ctx, req(&customerv1.SetSignInCodeRequest{On: true})); err != nil {
		t.Fatalf("turn back on: %v", err)
	}
	var events int
	if err := pool(t, customerURL).QueryRow(ctx, `SELECT count(DISTINCT action) FROM auth.events WHERE action IN ('account.email_code_off', 'account.email_code_on') AND occurred_at > now() - interval '1 minute'`).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 2 {
		t.Fatalf("audit events = %d, want both changes", events)
	}
	if res := idpCallback(t, srv, "/orgs", customerAccount).finish(t, srv, ""); !strings.HasPrefix(res.Header.Get("Location"), "/sign-in/verify") {
		t.Fatalf("code back on, but the sign-in went to %s", res.Header.Get("Location"))
	}
}
