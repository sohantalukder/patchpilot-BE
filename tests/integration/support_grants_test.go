//go:build integration

package integration

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"

	adminv1 "github.com/sohantalukder/patchpilot/internal/gen/admin/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/admin/v1/adminv1connect"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
)

func staffSupportClient(srv *httptest.Server, p person) adminv1connect.SupportClient {
	return adminv1connect.NewSupportClient(srv.Client(), srv.URL, connect.WithProtoJSON(),
		connect.WithInterceptors(withHeaders(staffOrigin, staffAccount.cookie+"="+p.Token)))
}

func supportClient(srv *httptest.Server, p person) customerv1connect.SupportClient {
	return customerv1connect.NewSupportClient(srv.Client(), srv.URL, connect.WithProtoJSON(),
		connect.WithInterceptors(withHeaders(customerOrigin, customerAccount.cookie+"="+p.Token)))
}

// TestSupportGrantsNeedConsentAndEnd checks ADR-0020 end to end: only support
// staff ask, only owners with a fresh sign-in consent, nothing is readable
// before consent or after revoke, another staff member never rides on
// someone's grant, the view leaves out people, tokens and signing material,
// the database refuses admin-api's reads without a grant, and every step is
// audited for staff and for the organization.
func TestSupportGrantsNeedConsentAndEnd(t *testing.T) {
	ctx := context.Background()
	srv, staff := customerServer(t), staffServer(t, "mfa")
	owner, admin, dev := newCustomer(t, "owner"), newCustomer(t, "admin"), newCustomer(t, "dev")
	org := newOrgFor(t, orgClient(srv, owner), "Support me").GetId()
	join(t, srv, owner, org, admin, customerv1.Role_ROLE_ADMIN)
	join(t, srv, owner, org, dev, customerv1.Role_ROLE_DEVELOPER)
	newApp(t, srv, owner, org, "support-app")

	sam, kim, ops := newStaff(t, "support-sam"), newStaff(t, "support-kim"), newStaff(t, "ops-olu")
	for p, role := range map[*person]string{&sam: "support", &kim: "support", &ops: "operations"} {
		if _, err := pool(t, ownerURL).Exec(ctx, "INSERT INTO staff.role_assignments (identity_id, role) VALUES ($1, $2)", p.ID, role); err != nil {
			t.Fatal(err)
		}
	}
	ask := func(p person, purpose string) (*adminv1.SupportGrant, error) {
		res, err := staffSupportClient(staff, p).RequestAccess(ctx, req(&adminv1.RequestAccessRequest{OrganizationId: org, Purpose: purpose}))
		if err != nil {
			return nil, err
		}
		return res.Msg.GetData().GetGrant(), nil
	}
	view := func(p person) (*adminv1.GetSupportViewData, error) {
		res, err := staffSupportClient(staff, p).GetSupportView(ctx, req(&adminv1.GetSupportViewRequest{OrganizationId: org}))
		if err != nil {
			return nil, err
		}
		return res.Msg.GetData(), nil
	}

	_, err := ask(ops, "Checking a failed rollout for the customer")
	wantCode(t, "operations asking", err, connect.CodePermissionDenied)
	_, err = ask(sam, "too short")
	wantCode(t, "short purpose", err, connect.CodeInvalidArgument)
	g, err := ask(sam, "Customer asked why their Android rollout paused")
	if err != nil || g.GetStatus() != "requested" {
		t.Fatalf("request = %v, %v", g, err)
	}
	_, err = ask(sam, "Asking again while the first request is open")
	wantCode(t, "second open request", err, connect.CodeAlreadyExists)
	_, err = view(sam)
	wantCode(t, "view before consent", err, connect.CodeNotFound)

	approve := func(p person, hours int32) error {
		_, err := supportClient(srv, p).ApproveGrant(ctx, req(&customerv1.ApproveGrantRequest{OrganizationId: org, GrantId: g.GetId(), Hours: hours}))
		return err
	}
	wantCode(t, "developer listing grants", func() error {
		_, err := supportClient(srv, dev).ListGrants(ctx, req(&customerv1.ListGrantsRequest{OrganizationId: org}))
		return err
	}(), connect.CodePermissionDenied)
	wantCode(t, "admin approving", approve(admin, 4), connect.CodePermissionDenied)
	wantCode(t, "owner with an old sign-in", approve(staleCustomerSession(t, owner), 4), connect.CodeFailedPrecondition)
	wantCode(t, "zero hours", approve(owner, 0), connect.CodeInvalidArgument)
	wantCode(t, "73 hours", approve(owner, 73), connect.CodeInvalidArgument)
	if err := approve(owner, 4); err != nil {
		t.Fatalf("owner approving: %v", err)
	}
	listed, err := supportClient(srv, admin).ListGrants(ctx, req(&customerv1.ListGrantsRequest{OrganizationId: org}))
	if err != nil || len(listed.Msg.GetData().GetGrants()) != 1 || listed.Msg.GetData().GetGrants()[0].GetStatus() != "active" || listed.Msg.GetData().GetGrants()[0].GetStaffName() == "" {
		t.Fatalf("admin's list = %v, %v; want one active grant naming the staff member", listed, err)
	}

	v, err := view(sam)
	if err != nil || v.GetOrganizationName() != "Support me" || len(v.GetApps()) != 1 || len(v.GetApps()[0].GetChannels()) == 0 || len(v.GetAuditEvents()) == 0 || v.GetExpireTime() == nil {
		t.Fatalf("view under the grant = %v, %v", v, err)
	}
	if raw := v.String(); strings.Contains(raw, owner.Email) || strings.Contains(raw, admin.Email) || strings.Contains(raw, "ppat_") {
		t.Fatalf("the view shows people or tokens: %s", raw)
	}
	_, err = view(kim)
	wantCode(t, "another support member", err, connect.CodeNotFound)

	// The database itself: admin-api's role sees nothing without the grant, even naming the organization.
	var rows int
	tx, err := pool(t, adminURL).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "SELECT set_config('app.org_id', $1, true), set_config('app.staff_id', $2, true)", org, kim.ID.String()); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM apps").Scan(&rows); err != nil || rows != 0 {
		t.Fatalf("admin role without a grant sees %d apps (%v), want 0", rows, err)
	}
	if _, err := tx.Exec(ctx, "SELECT actor_id FROM audit_events LIMIT 1"); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("admin role reading audit actors: %v, want permission denied", err)
	}
	_ = tx.Rollback(ctx)

	if _, err := supportClient(srv, admin).RevokeGrant(ctx, req(&customerv1.RevokeGrantRequest{OrganizationId: org, GrantId: g.GetId()})); err != nil {
		t.Fatalf("admin revoking: %v", err)
	}
	_, err = view(sam)
	wantCode(t, "view after revoke", err, connect.CodeNotFound)
	_, err = supportClient(srv, admin).RevokeGrant(ctx, req(&customerv1.RevokeGrantRequest{OrganizationId: org, GrantId: g.GetId()}))
	wantCode(t, "revoking twice", err, connect.CodeNotFound)

	// Expiry ends a grant with nothing to run.
	g2, err := ask(sam, "Following up on the paused Android rollout")
	if err != nil {
		t.Fatal(err)
	}
	g = g2
	if err := approve(owner, 1); err != nil {
		t.Fatal(err)
	}
	expire, err := pool(t, ownerURL).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := expire.Exec(ctx, "ALTER TABLE support_grants NO FORCE ROW LEVEL SECURITY"); err != nil {
		t.Fatal(err)
	}
	tag, err := expire.Exec(ctx, "UPDATE support_grants SET decided_at = now() - interval '2 hours', expires_at = now() - interval '1 hour' WHERE id = $1", g.GetId())
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("expiring the grant: %v rows, %v", tag.RowsAffected(), err)
	}
	if _, err := expire.Exec(ctx, "ALTER TABLE support_grants FORCE ROW LEVEL SECURITY"); err != nil {
		t.Fatal(err)
	}
	if err := expire.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	_, err = view(sam)
	wantCode(t, "view after expiry", err, connect.CodeNotFound)
	mine, err := staffSupportClient(staff, sam).ListMyGrants(ctx, req(&adminv1.ListMyGrantsRequest{}))
	if err != nil || mine.Msg.GetData().GetGrants()[0].GetStatus() != "expired" || mine.Msg.GetData().GetGrants()[0].GetOrganizationName() != "" {
		t.Fatalf("staff list after expiry = %v, %v; want expired without the organization's name", mine, err)
	}

	for action, want := range map[string]int{"support.request": 2, "support.view": 1} {
		var n int
		if err := pool(t, ownerURL).QueryRow(ctx, "SELECT count(*) FROM staff.audit_events WHERE action = $1 AND outcome = 'success' AND actor_id = $2", action, sam.ID).Scan(&n); err != nil || n != want {
			t.Errorf("staff audit %s = %d %v, want %d", action, n, err, want)
		}
	}
	for action, want := range map[string]int{"support.request": 2, "support.approve": 2, "support.revoke": 1, "support.view": 1} {
		if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = '"+action+"' AND outcome = 'success'"); n != want {
			t.Errorf("organization audit %s = %d, want %d", action, n, want)
		}
	}
}
