//go:build integration

package integration

import (
	"context"
	"strings"
	"sync"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/patchpilot/customer/v1"
)

func TestRolesLimitWhatMembersCanDo(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	owner, admin, viewer := newCustomer(t, "owner"), newCustomer(t, "admin"), newCustomer(t, "viewer")
	org := newOrgFor(t, orgClient(srv, owner), "Roles").GetId()
	adminID := join(t, srv, owner, org, admin, customerv1.Role_ROLE_ADMIN)
	viewerID := join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	ownerID := memberID(t, srv, owner, org, owner)

	v := orgClient(srv, viewer)
	if _, err := v.ListMembers(ctx, req(&customerv1.ListMembersRequest{OrganizationId: org})); err != nil {
		t.Fatalf("viewer ListMembers: %v", err)
	}
	_, err := v.RenameOrganization(ctx, req(&customerv1.RenameOrganizationRequest{OrganizationId: org, Name: "x"}))
	wantCode(t, "viewer rename", err, connect.CodePermissionDenied)
	_, err = v.CreateInvitation(ctx, req(&customerv1.CreateInvitationRequest{OrganizationId: org, Email: "z@example.test", Role: customerv1.Role_ROLE_VIEWER}))
	wantCode(t, "viewer invite", err, connect.CodePermissionDenied)
	_, err = v.ChangeMemberRole(ctx, req(&customerv1.ChangeMemberRoleRequest{OrganizationId: org, MemberId: viewerID, Role: customerv1.Role_ROLE_OWNER}))
	wantCode(t, "viewer self-promotion", err, connect.CodePermissionDenied)
	_, err = v.ListAuditEvents(ctx, req(&customerv1.ListAuditEventsRequest{OrganizationId: org}))
	wantCode(t, "viewer audit", err, connect.CodePermissionDenied)
	_, err = v.RemoveMember(ctx, req(&customerv1.RemoveMemberRequest{OrganizationId: org, MemberId: adminID}))
	wantCode(t, "viewer removes admin", err, connect.CodePermissionDenied)

	a := orgClient(srv, admin)
	_, err = a.ChangeMemberRole(ctx, req(&customerv1.ChangeMemberRoleRequest{OrganizationId: org, MemberId: viewerID, Role: customerv1.Role_ROLE_OWNER}))
	wantCode(t, "admin grants owner", err, connect.CodePermissionDenied)
	_, err = a.ChangeMemberRole(ctx, req(&customerv1.ChangeMemberRoleRequest{OrganizationId: org, MemberId: ownerID, Role: customerv1.Role_ROLE_VIEWER}))
	wantCode(t, "admin demotes owner", err, connect.CodePermissionDenied)
	_, err = a.RemoveMember(ctx, req(&customerv1.RemoveMemberRequest{OrganizationId: org, MemberId: ownerID}))
	wantCode(t, "admin removes owner", err, connect.CodePermissionDenied)
	_, err = a.CreateInvitation(ctx, req(&customerv1.CreateInvitationRequest{OrganizationId: org, Email: "o@example.test", Role: customerv1.Role_ROLE_OWNER}))
	wantCode(t, "owner invitation", err, connect.CodeInvalidArgument)
	_, err = a.ChangeMemberRole(ctx, req(&customerv1.ChangeMemberRoleRequest{OrganizationId: org, MemberId: viewerID, Role: customerv1.Role_ROLE_UNSPECIFIED}))
	wantCode(t, "unspecified role", err, connect.CodeInvalidArgument)
	if _, err := a.ChangeMemberRole(ctx, req(&customerv1.ChangeMemberRoleRequest{OrganizationId: org, MemberId: viewerID, Role: customerv1.Role_ROLE_DEVELOPER})); err != nil {
		t.Fatalf("admin changes viewer to developer: %v", err)
	}

	// Refusals are audited with the actor, and nothing else is written.
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE outcome = 'denied' AND actor_id = $1", viewer.ID); n != 5 {
		t.Fatalf("denied audit events for the viewer = %d, want 5", n)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM organizations WHERE name = 'Roles'"); n != 1 {
		t.Fatal("a refused rename changed the organization name")
	}
}

func TestTheLastOwnerStays(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	owner, other := newCustomer(t, "owner"), newCustomer(t, "other")
	org := newOrgFor(t, orgClient(srv, owner), "Owners").GetId()
	ownerID := memberID(t, srv, owner, org, owner)
	o := orgClient(srv, owner)

	_, err := o.ChangeMemberRole(ctx, req(&customerv1.ChangeMemberRoleRequest{OrganizationId: org, MemberId: ownerID, Role: customerv1.Role_ROLE_ADMIN}))
	wantCode(t, "sole owner demotes self", err, connect.CodeFailedPrecondition)
	_, err = o.RemoveMember(ctx, req(&customerv1.RemoveMemberRequest{OrganizationId: org, MemberId: ownerID}))
	wantCode(t, "sole owner leaves", err, connect.CodeFailedPrecondition)

	otherID := join(t, srv, owner, org, other, customerv1.Role_ROLE_ADMIN)
	if _, err := o.ChangeMemberRole(ctx, req(&customerv1.ChangeMemberRoleRequest{OrganizationId: org, MemberId: otherID, Role: customerv1.Role_ROLE_OWNER})); err != nil {
		t.Fatal(err)
	}
	if _, err := o.RemoveMember(ctx, req(&customerv1.RemoveMemberRequest{OrganizationId: org, MemberId: ownerID})); err != nil {
		t.Fatalf("an owner leaves while another owner remains: %v", err)
	}
	_, err = o.ListMembers(ctx, req(&customerv1.ListMembersRequest{OrganizationId: org}))
	wantCode(t, "former owner lists members", err, connect.CodeNotFound)
}

// Two owners demoting each other at the same time must not leave the
// organization without an owner.
func TestConcurrentOwnerDemotionsKeepAnOwner(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	for range 5 {
		a, b := newCustomer(t, "a"), newCustomer(t, "b")
		org := newOrgFor(t, orgClient(srv, a), "Race").GetId()
		bID := join(t, srv, a, org, b, customerv1.Role_ROLE_ADMIN)
		if _, err := orgClient(srv, a).ChangeMemberRole(ctx, req(&customerv1.ChangeMemberRoleRequest{OrganizationId: org, MemberId: bID, Role: customerv1.Role_ROLE_OWNER})); err != nil {
			t.Fatal(err)
		}
		aID := memberID(t, srv, a, org, a)

		var wg sync.WaitGroup
		for _, pair := range [][2]any{{a, bID}, {b, aID}} {
			wg.Add(1)
			go func(p person, target string) {
				defer wg.Done()
				_, _ = orgClient(srv, p).ChangeMemberRole(ctx, req(&customerv1.ChangeMemberRoleRequest{OrganizationId: org, MemberId: target, Role: customerv1.Role_ROLE_ADMIN}))
			}(pair[0].(person), pair[1].(string))
		}
		wg.Wait()

		if n := countInOrg(t, org, "SELECT count(*) FROM memberships WHERE role = 'owner'"); n != 1 {
			t.Fatalf("owners after concurrent demotions = %d, want exactly 1", n)
		}
	}
}

func TestInvitationRules(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	owner, bob, eve := newCustomer(t, "owner"), newCustomer(t, "bob"), newCustomer(t, "eve")
	org := newOrgFor(t, orgClient(srv, owner), "Invites").GetId()
	accept := func(p person, token string) error {
		_, err := orgClient(srv, p).AcceptInvitation(ctx, req(&customerv1.AcceptInvitationRequest{Token: token}))
		return err
	}

	token := invite(t, orgClient(srv, owner), org, bob, customerv1.Role_ROLE_QA)
	wantCode(t, "someone else's invitation", accept(eve, token), connect.CodeFailedPrecondition)
	if err := accept(bob, token); err != nil {
		t.Fatal(err)
	}
	wantCode(t, "reused invitation", accept(bob, token), connect.CodeFailedPrecondition)

	again := invite(t, orgClient(srv, owner), org, bob, customerv1.Role_ROLE_QA)
	wantCode(t, "already a member", accept(bob, again), connect.CodeAlreadyExists)

	revoked := invite(t, orgClient(srv, owner), org, eve, customerv1.Role_ROLE_QA)
	list := must(orgClient(srv, owner).ListInvitations(ctx, req(&customerv1.ListInvitationsRequest{OrganizationId: org}))).Msg.GetInvitations()
	for _, inv := range list {
		if strings.EqualFold(inv.GetEmail(), eve.Email) {
			if _, err := orgClient(srv, owner).RevokeInvitation(ctx, req(&customerv1.RevokeInvitationRequest{OrganizationId: org, InvitationId: inv.GetId()})); err != nil {
				t.Fatal(err)
			}
		}
	}
	wantCode(t, "revoked invitation", accept(eve, revoked), connect.CodeFailedPrecondition)

	expired := invite(t, orgClient(srv, owner), org, eve, customerv1.Role_ROLE_QA)
	if err := execInTenant(pool(t, ownerURL), uuid.MustParse(org), "UPDATE invitations SET expires_at = now() - interval '1 second' WHERE token_hash = $1", tokenHash(expired)); err != nil {
		t.Fatal(err)
	}
	wantCode(t, "expired invitation", accept(eve, expired), connect.CodeFailedPrecondition)
	wantCode(t, "made-up token", accept(eve, randomSuffix()+randomSuffix()+randomSuffix()+randomSuffix()), connect.CodeFailedPrecondition)

	for _, email := range []string{"", "not-an-email", "Bob <bob@example.test>", "a@b.test, c@d.test"} {
		_, err := orgClient(srv, owner).CreateInvitation(ctx, req(&customerv1.CreateInvitationRequest{OrganizationId: org, Email: email, Role: customerv1.Role_ROLE_QA}))
		wantCode(t, "invite "+email, err, connect.CodeInvalidArgument)
	}
}
