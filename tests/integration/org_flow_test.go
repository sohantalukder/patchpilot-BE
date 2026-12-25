//go:build integration

package integration

import (
	"context"
	"github.com/google/uuid"
	"net/http/httptest"
	"slices"
	"testing"

	"connectrpc.com/connect"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
)

// newOrgFor creates an organization owned by the client's caller, on the
// Business plan so tests about other things aren't stopped by Free limits.
func newOrgFor(t *testing.T, c customerv1connect.OrganizationsClient, name string) *customerv1.Organization {
	t.Helper()
	org := newFreeOrgFor(t, c, name)
	onPlan(t, uuid.MustParse(org.GetId()), "business")
	return org
}

// newFreeOrgFor creates an organization on the Free plan.
func newFreeOrgFor(t *testing.T, c customerv1connect.OrganizationsClient, name string) *customerv1.Organization {
	t.Helper()
	res, err := c.CreateOrganization(context.Background(), req(&customerv1.CreateOrganizationRequest{Name: name}))
	if err != nil {
		t.Fatal(err)
	}
	return res.Msg.GetData().GetOrganization()
}

// invite has owner invite p with role and returns the token.
func invite(t *testing.T, c customerv1connect.OrganizationsClient, orgID string, p person, role customerv1.Role) string {
	t.Helper()
	res, err := c.CreateInvitation(context.Background(), req(&customerv1.CreateInvitationRequest{OrganizationId: orgID, Email: p.Email, Role: role}))
	if err != nil {
		t.Fatal(err)
	}
	return res.Msg.GetData().GetToken()
}

// join adds p to the organization with role, through a real invitation.
func join(t *testing.T, srv *httptest.Server, owner person, orgID string, p person, role customerv1.Role) string {
	t.Helper()
	token := invite(t, orgClient(srv, owner), orgID, p, role)
	if _, err := orgClient(srv, p).AcceptInvitation(context.Background(), req(&customerv1.AcceptInvitationRequest{Token: token})); err != nil {
		t.Fatal(err)
	}
	return memberID(t, srv, owner, orgID, p)
}

func memberID(t *testing.T, srv *httptest.Server, viewer person, orgID string, p person) string {
	t.Helper()
	res, err := orgClient(srv, viewer).ListMembers(context.Background(), req(&customerv1.ListMembersRequest{OrganizationId: orgID}))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range res.Msg.GetData().GetMembers() {
		if m.GetIdentityId() == p.ID.String() {
			return m.GetId()
		}
	}
	t.Fatalf("%s is not a member", p.Email)
	return ""
}

// Plan P2 gate: create and join an organization.
func TestCreateAndJoinOrganization(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	alice, bob := newCustomer(t, "alice"), newCustomer(t, "bob")

	org := newOrgFor(t, orgClient(srv, alice), "  Acme Mobile  ")
	if org.GetName() != "Acme Mobile" || org.GetMyRole() != customerv1.Role_ROLE_OWNER || org.GetId() == "" {
		t.Fatalf("created org = %+v", org)
	}

	token := invite(t, orgClient(srv, alice), org.GetId(), bob, customerv1.Role_ROLE_DEVELOPER)
	if len(token) != 43 {
		t.Fatalf("invitation token length = %d, want 43", len(token))
	}
	joined, err := orgClient(srv, bob).AcceptInvitation(ctx, req(&customerv1.AcceptInvitationRequest{Token: token}))
	if err != nil {
		t.Fatal(err)
	}
	if joined.Msg.GetData().GetOrganization().GetId() != org.GetId() || joined.Msg.GetData().GetOrganization().GetMyRole() != customerv1.Role_ROLE_DEVELOPER {
		t.Fatalf("joined = %+v", joined.Msg.GetData().GetOrganization())
	}

	mine, err := orgClient(srv, bob).ListOrganizations(ctx, req(&customerv1.ListOrganizationsRequest{}))
	if err != nil || len(mine.Msg.GetData().GetOrganizations()) != 1 || mine.Msg.GetData().GetOrganizations()[0].GetId() != org.GetId() {
		t.Fatalf("bob's organizations = %v, err %v", mine.Msg.GetData().GetOrganizations(), err)
	}
	members, err := orgClient(srv, bob).ListMembers(ctx, req(&customerv1.ListMembersRequest{OrganizationId: org.GetId()}))
	if err != nil || len(members.Msg.GetData().GetMembers()) != 2 {
		t.Fatalf("members = %v, err %v", members.Msg.GetData().GetMembers(), err)
	}

	if n := countInOrg(t, org.GetId(), "SELECT count(*) FROM invitations WHERE token_hash = $1 AND accepted_by = $2", tokenHash(token), bob.ID); n != 1 {
		t.Fatalf("accepted invitation stored by hash = %d, want 1", n)
	}

	events, err := orgClient(srv, alice).ListAuditEvents(ctx, req(&customerv1.ListAuditEventsRequest{OrganizationId: org.GetId()}))
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, e := range events.Msg.GetData().GetEvents() {
		actions = append(actions, e.GetAction())
		if e.GetRequestId() == "" || e.GetRequestId() == "internal" || e.GetActorType() != "identity" {
			t.Errorf("audit event lacks request id or actor: %+v", e)
		}
	}
	for _, want := range []string{"organization.create", "invitation.create", "invitation.accept", "member.add"} {
		if !slices.Contains(actions, want) {
			t.Errorf("audit log %v lacks %s", actions, want)
		}
	}
}

func TestOrganizationNamesAreValidated(t *testing.T) {
	c := orgClient(customerServer(t), newCustomer(t, "dana"))
	for _, name := range []string{"", "   ", string(make([]rune, 101)), "bad\x00name", "tab\tname"} {
		_, err := c.CreateOrganization(context.Background(), req(&customerv1.CreateOrganizationRequest{Name: name}))
		wantCode(t, "name "+name, err, connect.CodeInvalidArgument)
	}
}
