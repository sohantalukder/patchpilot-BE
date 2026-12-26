//go:build integration

package integration

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
	adminv1 "github.com/sohantalukder/patchpilot/internal/gen/admin/v1"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/store/authstore"
)

// Login CSRF (ASVS V10.1.2): a real IdP callback only signs in the browser
// that started the flow.
func TestCallbackFromAnotherBrowserIsRefused(t *testing.T) {
	srv := customerServer(t)
	cb := idpCallback(t, srv, "/", customerAccount)

	other := get(t, noRedirect, srv.URL+"/v1/auth/login")
	for name, login := range map[string]*http.Cookie{"no login cookie": nil, "another flow's cookie": loginCookie(t, other)} {
		res := callbackWith(t, srv, cb.RawQuery, login, "")
		if res.StatusCode != http.StatusBadRequest {
			t.Fatalf("%s: callback = %d, want 400", name, res.StatusCode)
		}
		for _, c := range res.Cookies() {
			if c.Name == customerAccount.cookie && c.Value != "" {
				t.Fatalf("%s: a refused callback set a session cookie", name)
			}
		}
	}
}

func TestLoginCookieIsShortLivedLaxAndClearedOnCallback(t *testing.T) {
	srv := customerServer(t)
	res := get(t, noRedirect, srv.URL+"/v1/auth/login")
	c := loginCookie(t, res)
	if c.Name != "__Host-pp_session_login" || !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.MaxAge <= 0 || c.MaxAge > 600 {
		t.Fatalf("login cookie = %+v", c)
	}
	u, _ := url.Parse(res.Header.Get("Location"))
	if c.Value != u.Query().Get("state") {
		t.Fatal("login cookie does not carry the flow's state")
	}
	done := callbackWith(t, srv, "code=x&state="+url.QueryEscape(c.Value), c, "")
	if !strings.Contains(strings.Join(done.Header.Values("Set-Cookie"), "\n"), "__Host-pp_session_login=; Path=/; Max-Age=0") {
		t.Fatalf("callback did not clear the login cookie: %v", done.Header.Values("Set-Cookie"))
	}
}

// V7.2.4: signing in again (or stepping up) ends the session the browser held.
func TestSignInEndsThePreviousSession(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	first := signIn(t, srv, "/")
	res := idpCallback(t, srv, "/", customerAccount).finish(t, srv, first.Token)
	if res.StatusCode != http.StatusFound {
		t.Fatalf("second sign-in = %d", res.StatusCode)
	}
	_, err := sessionClient(srv, customerOrigin, first.Token).GetMe(ctx, req(&customerv1.GetMeRequest{}))
	wantCode(t, "old session after a new sign-in", err, connect.CodeUnauthenticated)
}

// V7.4.3: sign out everywhere ends every session of the identity, not others'.
func TestLogoutEverywhereEndsEverySessionOfTheCaller(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	alice, bob := newCustomer(t, "alice"), newCustomer(t, "bob")
	phone := randomSuffix() + randomSuffix() + randomSuffix()
	if err := authstore.NewIdentityStore(pool(t, customerURL)).InsertSession(ctx, alice.ID, tokenHash(phone), time.Now(), time.Hour, time.Hour); err != nil {
		t.Fatal(err)
	}

	res, err := sessionClient(srv, customerOrigin, alice.Token).LogoutEverywhere(ctx, req(&customerv1.LogoutEverywhereRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Header().Get("Set-Cookie"), "Max-Age=0") {
		t.Fatalf("cookie not cleared: %v", res.Header().Values("Set-Cookie"))
	}
	for name, token := range map[string]string{"this browser": alice.Token, "the phone": phone} {
		_, err := sessionClient(srv, customerOrigin, token).GetMe(ctx, req(&customerv1.GetMeRequest{}))
		wantCode(t, name+" after logout everywhere", err, connect.CodeUnauthenticated)
	}
	if _, err := sessionClient(srv, customerOrigin, bob.Token).GetMe(ctx, req(&customerv1.GetMeRequest{})); err != nil {
		t.Fatalf("another person's session ended too: %v", err)
	}
	var n int
	if err := pool(t, ownerURL).QueryRow(ctx, "SELECT count(*) FROM auth.events WHERE identity_id = $1 AND action = 'session.sign_out_all'", alice.ID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("sign_out_all events = %d, err %v; want 1", n, err)
	}
}

// V7.4.2, V7.4.5: a staff admin can end another staff member's sessions; it
// needs staff_admin and a recent sign-in, never works on oneself, and is audited.
func TestStaffAdminEndsAnotherStaffMembersSessions(t *testing.T) {
	ctx := context.Background()
	srv := staffServer(t, "mfa")
	admin, sam := newStaff(t, "admin"), newStaff(t, "sam")
	bootstrapStaffAdmin(t, admin)
	samLaptop := newStaffSessionFor(t, sam)

	_, err := staffRolesClient(srv, sam).EndStaffSessions(ctx, req(&adminv1.EndStaffSessionsRequest{IdentityId: admin.ID.String()}))
	wantCode(t, "non-admin ends an admin's sessions", err, connect.CodePermissionDenied)
	_, err = staffRolesClient(srv, admin).EndStaffSessions(ctx, req(&adminv1.EndStaffSessionsRequest{IdentityId: admin.ID.String()}))
	wantCode(t, "admin ends own sessions", err, connect.CodeFailedPrecondition)
	_, err = staffRolesClient(srv, admin).EndStaffSessions(ctx, req(&adminv1.EndStaffSessionsRequest{IdentityId: newCustomer(t, "c").ID.String()}))
	wantCode(t, "a customer identity", err, connect.CodeNotFound)

	if _, err := pool(t, ownerURL).Exec(ctx, "UPDATE staff.sessions SET auth_time = now() - interval '1 hour' WHERE token_hash = $1", tokenHash(admin.Token)); err != nil {
		t.Fatal(err)
	}
	_, err = staffRolesClient(srv, admin).EndStaffSessions(ctx, req(&adminv1.EndStaffSessionsRequest{IdentityId: sam.ID.String()}))
	wantCode(t, "stale sign-in", err, connect.CodeFailedPrecondition)

	fresh := newStaffSessionFor(t, admin)
	if _, err := staffRolesClient(srv, fresh).EndStaffSessions(ctx, req(&adminv1.EndStaffSessionsRequest{IdentityId: sam.ID.String()})); err != nil {
		t.Fatal(err)
	}
	for name, p := range map[string]person{"sam": sam, "sam's laptop": samLaptop} {
		_, err := staffClient(srv, staffOrigin, staffAccount.cookie+"="+p.Token).GetMe(ctx, req(&adminv1.GetMeRequest{}))
		wantCode(t, name+" after the kill switch", err, connect.CodeUnauthenticated)
	}
	var ok, denied int
	err = pool(t, ownerURL).QueryRow(ctx, `SELECT
		count(*) FILTER (WHERE outcome = 'success' AND actor_id = $1 AND target_id = $2),
		count(*) FILTER (WHERE outcome = 'denied')
		FROM staff.audit_events WHERE action = 'staff_session.end_all' AND (actor_id = $1 OR actor_id = $2)`, admin.ID, sam.ID).Scan(&ok, &denied)
	if err != nil || ok != 1 || denied != 2 {
		t.Fatalf("audit: success %d, denied %d, err %v; want 1, 2", ok, denied, err)
	}
}

// logoutFor is a provider whose logout tokens always name (issuer, subject).
type logoutFor struct {
	acceptAnyCode
	issuer, subject string
}

func (l logoutFor) VerifyLogoutToken(context.Context, string) (string, string, error) {
	return l.issuer, l.subject, nil
}

// V7.4.2: a back-channel logout from the IdP ends every session of that person.
func TestBackchannelLogoutEndsThePersonsSessions(t *testing.T) {
	ctx := context.Background()
	alice, bob := newCustomer(t, "alice"), newCustomer(t, "bob")
	var iss, sub string
	if err := pool(t, ownerURL).QueryRow(ctx, "SELECT issuer, subject FROM auth.identities WHERE id = $1", alice.ID).Scan(&iss, &sub); err != nil {
		t.Fatal(err)
	}
	store := authstore.NewIdentityStore(pool(t, customerURL))
	if err := identity.NewService(store, logoutFor{issuer: iss, subject: sub}, identity.CustomerTimeouts).BackchannelLogout(ctx, "token"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ActiveSession(ctx, tokenHash(alice.Token)); err != identity.ErrNotFound {
		t.Fatalf("alice's session after back-channel logout: err = %v, want ErrNotFound", err)
	}
	if _, err := store.ActiveSession(ctx, tokenHash(bob.Token)); err != nil {
		t.Fatalf("bob's session ended too: %v", err)
	}
	unknown := identity.NewService(store, logoutFor{issuer: iss, subject: "never-seen"}, identity.CustomerTimeouts)
	if err := unknown.BackchannelLogout(ctx, "token"); err != nil {
		t.Fatalf("unknown subject: %v, want nil", err)
	}
}

// The real endpoint refuses a token that isn't a valid logout token, never caches, and needs no session.
func TestBackchannelLogoutEndpointRejectsInvalidTokens(t *testing.T) {
	srv := customerServer(t)
	for name, body := range map[string]string{"missing": "", "not a JWT": "logout_token=x", "two tokens": "logout_token=a&logout_token=b"} {
		res, err := srv.Client().Post(srv.URL+"/v1/auth/backchannel-logout", "application/x-www-form-urlencoded", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusBadRequest || res.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: status %d, Cache-Control %q; want 400, no-store", name, res.StatusCode, res.Header.Get("Cache-Control"))
		}
	}
}
