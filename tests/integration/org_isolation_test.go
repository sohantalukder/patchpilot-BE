//go:build integration

package integration

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// Plan P2 gate: two real tenants deny access to each other's nested resources.
// Every OrganizationService method is tried with the other tenant's IDs, both
// directly and nested under the caller's own organization.
func TestTenantsCannotReachEachOthersResources(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	alice, bob, carol := newCustomer(t, "alice"), newCustomer(t, "bob"), newCustomer(t, "carol")
	orgA := newOrgFor(t, orgClient(srv, alice), "Tenant A").GetId()
	bobInA := join(t, srv, alice, orgA, bob, customerv1.Role_ROLE_VIEWER)
	aliceInA := memberID(t, srv, alice, orgA, alice)
	invInA, err := orgClient(srv, alice).CreateInvitation(ctx, req(&customerv1.CreateInvitationRequest{OrganizationId: orgA, Email: "x@example.test", Role: customerv1.Role_ROLE_QA}))
	if err != nil {
		t.Fatal(err)
	}
	orgB := newOrgFor(t, orgClient(srv, carol), "Tenant B").GetId()
	c := orgClient(srv, carol)

	for _, org := range []string{orgA, orgB} {
		// Under orgB (carol is owner) the IDs from A are foreign nested IDs.
		calls := map[string]error{}
		_, calls["ChangeMemberRole"] = c.ChangeMemberRole(ctx, req(&customerv1.ChangeMemberRoleRequest{OrganizationId: org, MemberId: bobInA, Role: customerv1.Role_ROLE_ADMIN}))
		_, calls["RemoveMember"] = c.RemoveMember(ctx, req(&customerv1.RemoveMemberRequest{OrganizationId: org, MemberId: aliceInA}))
		_, calls["RevokeInvitation"] = c.RevokeInvitation(ctx, req(&customerv1.RevokeInvitationRequest{OrganizationId: org, InvitationId: invInA.Msg.GetData().GetInvitation().GetId()}))
		if org == orgA {
			_, calls["GetOrganization"] = c.GetOrganization(ctx, req(&customerv1.GetOrganizationRequest{OrganizationId: org}))
			_, calls["RenameOrganization"] = c.RenameOrganization(ctx, req(&customerv1.RenameOrganizationRequest{OrganizationId: org, Name: "pwned"}))
			_, calls["ListMembers"] = c.ListMembers(ctx, req(&customerv1.ListMembersRequest{OrganizationId: org}))
			_, calls["CreateInvitation"] = c.CreateInvitation(ctx, req(&customerv1.CreateInvitationRequest{OrganizationId: org, Email: carol.Email, Role: customerv1.Role_ROLE_ADMIN}))
			_, calls["ListInvitations"] = c.ListInvitations(ctx, req(&customerv1.ListInvitationsRequest{OrganizationId: org}))
			_, calls["ListAuditEvents"] = c.ListAuditEvents(ctx, req(&customerv1.ListAuditEventsRequest{OrganizationId: org}))
		}
		for name, err := range calls {
			wantCode(t, name+" in "+map[bool]string{true: "A", false: "B"}[org == orgA], err, connect.CodeNotFound)
		}
	}

	// Malformed and random IDs look exactly like foreign ones.
	for _, id := range []string{"", "not-a-uuid", uuid.NewString(), "{" + orgA + "}"} {
		_, err := c.GetOrganization(ctx, req(&customerv1.GetOrganizationRequest{OrganizationId: id}))
		wantCode(t, "GetOrganization("+id+")", err, connect.CodeNotFound)
	}

	// Nothing in A changed.
	got, err := orgClient(srv, alice).GetOrganization(ctx, req(&customerv1.GetOrganizationRequest{OrganizationId: orgA}))
	if err != nil || got.Msg.GetData().GetOrganization().GetName() != "Tenant A" {
		t.Fatalf("tenant A after attempts = %v, %v", got, err)
	}
	if n := len(must(orgClient(srv, alice).ListMembers(ctx, req(&customerv1.ListMembersRequest{OrganizationId: orgA}))).Msg.GetData().GetMembers()); n != 2 {
		t.Fatalf("tenant A members = %d, want 2", n)
	}
	mine := must(c.ListOrganizations(ctx, req(&customerv1.ListOrganizationsRequest{}))).Msg.GetData().GetOrganizations()
	if len(mine) != 1 || mine[0].GetId() != orgB {
		t.Fatalf("carol's organizations = %v, want only B", mine)
	}
}

// RLS as the customer runtime role: with only an identity context, a
// transaction sees that identity's memberships and organizations and no
// invitations; a forged invite hash shows nothing.
func TestRLSScopesIdentityContext(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	alice, carol := newCustomer(t, "alice"), newCustomer(t, "carol")
	orgA := newOrgFor(t, orgClient(srv, alice), "RLS A").GetId()
	newOrgFor(t, orgClient(srv, carol), "RLS B")
	invite(t, orgClient(srv, alice), orgA, carol, customerv1.Role_ROLE_VIEWER)

	count := func(identity uuid.UUID, setting, value, query string) int {
		var n int
		err := pgx.BeginTxFunc(ctx, pool(t, customerURL), pgx.TxOptions{}, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "SELECT set_config('app.identity_id', $1, true)", identity.String()); err != nil {
				return err
			}
			if setting != "" {
				if _, err := tx.Exec(ctx, "SELECT set_config($1, $2, true)", setting, value); err != nil {
					return err
				}
			}
			return tx.QueryRow(ctx, query).Scan(&n)
		})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count(carol.ID, "", "", "SELECT count(*) FROM memberships"); n != 1 {
		t.Errorf("carol sees %d memberships, want only her own", n)
	}
	if n := count(carol.ID, "", "", "SELECT count(*) FROM organizations WHERE id = '"+orgA+"'"); n != 0 {
		t.Errorf("carol sees tenant A's organization row")
	}
	if n := count(carol.ID, "", "", "SELECT count(*) FROM invitations"); n != 0 {
		t.Errorf("carol sees %d invitations without a token", n)
	}
	forged := "0011223344556677889900aabbccddeeff00112233445566778899aabbccddee"
	if n := count(carol.ID, "app.invite_hash", forged, "SELECT count(*) FROM invitations"); n != 0 {
		t.Errorf("a forged invite hash shows %d invitations", n)
	}
	if n := count(carol.ID, "", "", "SELECT count(*) FROM audit_events"); n != 0 {
		t.Errorf("identity context alone shows %d audit events", n)
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}
