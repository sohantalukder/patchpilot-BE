//go:build integration

package integration

import (
	"context"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"

	adminv1 "github.com/sohantalukder/patchpilot/internal/gen/admin/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/admin/v1/adminv1connect"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

func auditClient(srv *httptest.Server, p person) adminv1connect.AuditClient {
	return adminv1connect.NewAuditClient(srv.Client(), srv.URL, connect.WithProtoJSON(),
		connect.WithInterceptors(withHeaders(staffOrigin, staffAccount.cookie+"="+p.Token)))
}

// TestAuditViewsNameTheActor checks P9.3: the organization's audit log says
// who acted in words (a member, an API token or PatchPilot) for owners and
// admins only, and the staff audit log is for staff admins and security,
// with refusals audited.
func TestAuditViewsNameTheActor(t *testing.T) {
	ctx := context.Background()
	srv, staff := customerServer(t), staffServer(t, "mfa")
	owner, dev := newCustomer(t, "Ola Owner"), newCustomer(t, "dev")
	org := newOrgFor(t, orgClient(srv, owner), "Audited").GetId()
	join(t, srv, owner, org, dev, customerv1.Role_ROLE_DEVELOPER)
	tx, err := pool(t, ownerURL).Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "SELECT set_config('app.org_id', $1, true)", org); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "INSERT INTO audit_events (org_id, action, outcome, request_id, actor_type) VALUES ($1, 'deployment.hold', 'success', 'r-test', 'system')", org); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	_, err = orgClient(srv, dev).ListAuditEvents(ctx, req(&customerv1.ListAuditEventsRequest{OrganizationId: org}))
	wantCode(t, "developer reading the audit log", err, connect.CodePermissionDenied)
	res, err := orgClient(srv, owner).ListAuditEvents(ctx, req(&customerv1.ListAuditEventsRequest{OrganizationId: org}))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, e := range res.Msg.GetData().GetEvents() {
		names[e.GetActorType()] = e.GetActorName()
	}
	if names["identity"] != "Ola Owner" || names["system"] != "PatchPilot" {
		t.Fatalf("actor names = %v, want the owner's name and PatchPilot", names)
	}

	admin, sam := newStaff(t, "Ada Admin"), newStaff(t, "support-sam")
	for p, role := range map[*person]string{&admin: "staff_admin", &sam: "support"} {
		if _, err := pool(t, ownerURL).Exec(ctx, "INSERT INTO staff.role_assignments (identity_id, role) VALUES ($1, $2)", p.ID, role); err != nil {
			t.Fatal(err)
		}
	}
	_, err = auditClient(staff, sam).ListStaffAudit(ctx, req(&adminv1.ListStaffAuditRequest{}))
	wantCode(t, "support reading the staff audit log", err, connect.CodePermissionDenied)
	// Like every paged list, a size out of range falls back to the default page of 50.
	if big, err := auditClient(staff, admin).ListStaffAudit(ctx, req(&adminv1.ListStaffAuditRequest{PageSize: 501})); err != nil || len(big.Msg.GetData().GetEvents()) > 50 {
		t.Fatalf("page too large: %v, want at most the default 50 events", err)
	}
	log, err := auditClient(staff, admin).ListStaffAudit(ctx, req(&adminv1.ListStaffAuditRequest{PageSize: 500}))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range log.Msg.GetData().GetEvents() {
		found = found || (e.GetActorName() == "support-sam" && e.GetAction() == "audit.read" && e.GetOutcome() == "denied")
	}
	if !found {
		t.Fatal("the staff audit log doesn't show support's refused read by name")
	}
}
