//go:build integration

package integration

import (
	"context"
	"os"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"

	adminv1 "github.com/sohantalukder/patchpilot/internal/gen/admin/v1"
)

// bootstrapStaffAdmin runs docs/ops/staff-bootstrap.sql as the schema owner,
// with psql variables substituted, after clearing earlier tests' admins.
func bootstrapStaffAdmin(t *testing.T, p person) {
	t.Helper()
	ctx := context.Background()
	owner := pool(t, ownerURL)
	if _, err := owner.Exec(ctx, "DELETE FROM staff.role_assignments"); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile("../../docs/ops/staff-bootstrap.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := strings.NewReplacer(":'staff_email'", "'"+p.Email+"'", ":'request_id'", "'bootstrap-test'").Replace(string(raw))
	// Like psql, each run gets its own connection: a failed script leaves its
	// explicit transaction aborted, which must not reach the shared pool.
	run := func() error {
		conn, err := pgx.Connect(ctx, os.Getenv(ownerURL))
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close(ctx)
		_, err = conn.Exec(ctx, sql)
		return err
	}
	if err := run(); err != nil {
		t.Fatalf("bootstrap script: %v", err)
	}
	if err := run(); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("second bootstrap run err = %v, want refusal", err)
	}
}

func TestStaffRolesAreDistinctAndOnlyStaffAdminsGrantThem(t *testing.T) {
	ctx := context.Background()
	srv := staffServer(t, "mfa")
	admin, sam, sue := newStaff(t, "admin"), newStaff(t, "support-sam"), newStaff(t, "sue")
	bootstrapStaffAdmin(t, admin)

	me := func(p person) []adminv1.StaffRole {
		res, err := staffClient(srv, staffOrigin, staffAccount.cookie+"="+p.Token).GetMe(ctx, req(&adminv1.GetMeRequest{}))
		if err != nil {
			t.Fatal(err)
		}
		return res.Msg.GetData().GetRoles()
	}
	// A staff_admin holds every role (founder decision 2026-12-26).
	if r := me(admin); len(r) != 5 {
		t.Fatalf("bootstrapped admin roles = %v, want all five", r)
	}
	if r := me(sam); len(r) != 0 {
		t.Fatalf("new staff roles = %v, want none", r)
	}

	a := staffRolesClient(srv, admin)
	if _, err := a.GrantStaffRole(ctx, req(&adminv1.GrantStaffRoleRequest{IdentityId: sam.ID.String(), Role: adminv1.StaffRole_STAFF_ROLE_SUPPORT})); err != nil {
		t.Fatal(err)
	}
	if r := me(sam); len(r) != 1 || r[0] != adminv1.StaffRole_STAFF_ROLE_SUPPORT {
		t.Fatalf("sam roles = %v, want support", r)
	}

	s := staffRolesClient(srv, sam)
	_, err := s.GrantStaffRole(ctx, req(&adminv1.GrantStaffRoleRequest{IdentityId: sue.ID.String(), Role: adminv1.StaffRole_STAFF_ROLE_SUPPORT}))
	wantCode(t, "support grants a role", err, connect.CodePermissionDenied)
	_, err = s.GrantStaffRole(ctx, req(&adminv1.GrantStaffRoleRequest{IdentityId: sam.ID.String(), Role: adminv1.StaffRole_STAFF_ROLE_STAFF_ADMIN}))
	wantCode(t, "support promotes self", err, connect.CodePermissionDenied)
	_, err = s.ListStaff(ctx, req(&adminv1.ListStaffRequest{}))
	wantCode(t, "support lists staff", err, connect.CodePermissionDenied)

	_, err = a.RevokeStaffRole(ctx, req(&adminv1.RevokeStaffRoleRequest{IdentityId: admin.ID.String(), Role: adminv1.StaffRole_STAFF_ROLE_STAFF_ADMIN}))
	wantCode(t, "admin revokes own role", err, connect.CodeFailedPrecondition)
	_, err = a.GrantStaffRole(ctx, req(&adminv1.GrantStaffRoleRequest{IdentityId: admin.ID.String(), Role: adminv1.StaffRole_STAFF_ROLE_SECURITY}))
	wantCode(t, "admin grants self", err, connect.CodeFailedPrecondition)
	_, err = a.GrantStaffRole(ctx, req(&adminv1.GrantStaffRoleRequest{IdentityId: sam.ID.String(), Role: adminv1.StaffRole_STAFF_ROLE_UNSPECIFIED}))
	wantCode(t, "unspecified role", err, connect.CodeInvalidArgument)
	_, err = a.GrantStaffRole(ctx, req(&adminv1.GrantStaffRoleRequest{IdentityId: newCustomer(t, "cust").ID.String(), Role: adminv1.StaffRole_STAFF_ROLE_SUPPORT}))
	wantCode(t, "grant to a customer identity", err, connect.CodeNotFound)

	if _, err := a.RevokeStaffRole(ctx, req(&adminv1.RevokeStaffRoleRequest{IdentityId: sam.ID.String(), Role: adminv1.StaffRole_STAFF_ROLE_SUPPORT})); err != nil {
		t.Fatal(err)
	}
	if r := me(sam); len(r) != 0 {
		t.Fatalf("sam roles after revoke = %v", r)
	}

	// Promoting to staff_admin grants all five roles, each audited; any one can still be revoked.
	if _, err := a.GrantStaffRole(ctx, req(&adminv1.GrantStaffRoleRequest{IdentityId: sue.ID.String(), Role: adminv1.StaffRole_STAFF_ROLE_STAFF_ADMIN})); err != nil {
		t.Fatal(err)
	}
	if r := me(sue); len(r) != 5 {
		t.Fatalf("new admin roles = %v, want all five", r)
	}
	if _, err := a.RevokeStaffRole(ctx, req(&adminv1.RevokeStaffRoleRequest{IdentityId: sue.ID.String(), Role: adminv1.StaffRole_STAFF_ROLE_SUPPORT})); err != nil {
		t.Fatal(err)
	}
	for _, r := range me(sue) {
		if r == adminv1.StaffRole_STAFF_ROLE_SUPPORT {
			t.Fatalf("support still held after revoke: %v", me(sue))
		}
	}

	var granted, denied, bootstrap int
	err = pool(t, ownerURL).QueryRow(ctx, `SELECT
		count(*) FILTER (WHERE action = 'staff_role.grant' AND outcome = 'success' AND actor_id = $1),
		count(*) FILTER (WHERE outcome = 'denied' AND actor_id = $2),
		count(*) FILTER (WHERE action = 'staff_role.bootstrap' AND actor_id IS NULL AND target_id = $1)
		FROM staff.audit_events`, admin.ID, sam.ID).Scan(&granted, &denied, &bootstrap)
	if err != nil || granted != 6 || denied != 3 || bootstrap != 5 {
		t.Fatalf("staff audit: grants %d, denials %d, bootstrap %d, err %v; want 6, 3, 5", granted, denied, bootstrap, err)
	}
}

// Plan P2 gate: support cannot impersonate. admin-api has no method that acts
// as a customer, and its database role cannot read customer tenant data.
func TestStaffCannotReachCustomerData(t *testing.T) {
	ctx := context.Background()
	for _, table := range []string{"memberships", "invitations", "organizations", "audit_events", "auth.sessions", "auth.identities"} {
		// SELECT *: the support-grant columns (ADR-0020) are never whole rows, and need a grant.
		if _, err := pool(t, adminURL).Exec(ctx, "SELECT * FROM "+table+" LIMIT 1"); sqlState(err) != insufficientPrivilege {
			t.Errorf("pp_admin_api reading %s: err = %v, want permission denied", table, err)
		}
	}
	srv := staffServer(t, "mfa")
	for _, path := range []string{
		"/customer.v1.Organizations/ListMembers",
		"/customer.v1.Session/GetMe",
	} {
		res, err := srv.Client().Post(srv.URL+path, "application/json", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 404 {
			t.Errorf("admin-api %s = %d, want 404", path, res.StatusCode)
		}
	}
}
