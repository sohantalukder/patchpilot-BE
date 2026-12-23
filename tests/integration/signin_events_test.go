//go:build integration

package integration

import (
	"context"
	"net/http"
	"testing"

	"connectrpc.com/connect"

	adminv1 "github.com/sohantalukder/patchpilot/internal/gen/patchpilot/admin/v1"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/patchpilot/customer/v1"
)

// Plan P2.4: sign-in, sign-out and rejected sign-ins are audited, with IDs only.
func TestSignInEventsAreRecorded(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	s := signIn(t, srv, "/")
	me := must(sessionClient(srv, customerOrigin, s.Token).GetMe(ctx, connect.NewRequest(&customerv1.GetMeRequest{}))).Msg.GetIdentityId()
	if _, err := sessionClient(srv, customerOrigin, s.Token).Logout(ctx, connect.NewRequest(&customerv1.LogoutRequest{})); err != nil {
		t.Fatal(err)
	}
	if res := get(t, noRedirect, srv.URL+"/v1/auth/callback?code=x&state="+randomSuffix()); res.StatusCode != http.StatusBadRequest {
		t.Fatalf("forged callback = %d", res.StatusCode)
	}

	var in, out, failed int
	err := pool(t, ownerURL).QueryRow(ctx, `SELECT
		count(*) FILTER (WHERE action = 'session.sign_in' AND outcome = 'success' AND identity_id = $1),
		count(*) FILTER (WHERE action = 'session.sign_out' AND outcome = 'success' AND identity_id = $1),
		count(*) FILTER (WHERE action = 'session.sign_in' AND outcome = 'failure' AND identity_id IS NULL AND occurred_at > now() - interval '1 minute')
		FROM auth.events`, me).Scan(&in, &out, &failed)
	if err != nil || in < 1 || out != 1 || failed < 1 {
		t.Fatalf("auth events: sign-in %d, sign-out %d, failures %d, err %v", in, out, failed, err)
	}
	if _, err := pool(t, customerURL).Exec(ctx, "DELETE FROM auth.events"); sqlState(err) != insufficientPrivilege {
		t.Fatalf("customer role deleting auth.events: err = %v, want permission denied", err)
	}
}

// Step-up: staff role changes need an IdP authentication less than 10 minutes old.
func TestStaffRoleChangesNeedRecentAuthentication(t *testing.T) {
	ctx := context.Background()
	srv := staffServer(t, "mfa")
	admin, target := newStaff(t, "admin"), newStaff(t, "target")
	bootstrapStaffAdmin(t, admin)
	if _, err := pool(t, ownerURL).Exec(ctx, "UPDATE staff.sessions SET auth_time = now() - interval '11 minutes' WHERE token_hash = $1", tokenHash(admin.Token)); err != nil {
		t.Fatal(err)
	}
	_, err := staffRolesClient(srv, admin).GrantStaffRole(ctx, req(&adminv1.GrantStaffRoleRequest{IdentityId: target.ID.String(), Role: adminv1.StaffRole_STAFF_ROLE_SUPPORT}))
	wantCode(t, "grant with stale authentication", err, connect.CodeFailedPrecondition)

	if _, err := pool(t, ownerURL).Exec(ctx, "UPDATE staff.sessions SET auth_time = NULL WHERE token_hash = $1", tokenHash(admin.Token)); err != nil {
		t.Fatal(err)
	}
	_, err = staffRolesClient(srv, admin).GrantStaffRole(ctx, req(&adminv1.GrantStaffRoleRequest{IdentityId: target.ID.String(), Role: adminv1.StaffRole_STAFF_ROLE_SUPPORT}))
	wantCode(t, "grant with unknown authentication time", err, connect.CodeFailedPrecondition)

	fresh := newStaffSessionFor(t, admin)
	if _, err := staffRolesClient(srv, fresh).GrantStaffRole(ctx, req(&adminv1.GrantStaffRoleRequest{IdentityId: target.ID.String(), Role: adminv1.StaffRole_STAFF_ROLE_SUPPORT})); err != nil {
		t.Fatalf("grant after re-authentication: %v", err)
	}

	res := get(t, noRedirect, srv.URL+"/v1/auth/login?reauth=true")
	if loc := res.Header.Get("Location"); res.StatusCode != http.StatusFound || !containsAll(loc, "max_age=0", "prompt=login", "acr_values=mfa") {
		t.Fatalf("step-up login redirect = %d %q", res.StatusCode, loc)
	}
}
