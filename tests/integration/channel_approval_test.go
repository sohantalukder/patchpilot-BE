//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/store/authstore"
)

// TestUpdatesAreNumberedAndOwnersChooseChannelApproval checks the founder's
// 2026-12-25 changes: updates count from 1 per app and platform, and an owner
// (only, with a fresh sign-in, audited) can let a channel deploy without a
// second member, so a solo team can ship to production.
func TestUpdatesAreNumberedAndOwnersChooseChannelApproval(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	startWorker(t)
	owner, admin := newCustomer(t, "owner"), newCustomer(t, "admin")
	org := newOrgFor(t, orgClient(srv, owner), "Solo").GetId()
	join(t, srv, owner, org, admin, customerv1.Role_ROLE_ADMIN)
	s := shipApp(t, srv, owner, org, newTrust(t), 1)
	second, _, _ := signedUpdate(t, srv, s, "v2", 1)

	ups, err := appClient(srv, owner).ListUpdates(ctx, req(&customerv1.ListUpdatesRequest{OrganizationId: org, AppId: s.app}))
	if err != nil {
		t.Fatal(err)
	}
	numbers := map[string]int32{}
	for _, u := range ups.Msg.GetData().GetUpdates() {
		numbers[u.GetId()] = u.GetNumber()
	}
	if numbers[s.update] != 1 || numbers[second] != 2 {
		t.Fatalf("update numbers = %v, want 1 and 2", numbers)
	}

	app, err := appClient(srv, owner).GetApp(ctx, req(&customerv1.GetAppRequest{OrganizationId: org, AppId: s.app}))
	if err != nil {
		t.Fatal(err)
	}
	var production string
	for _, c := range app.Msg.GetData().GetApp().GetChannels() {
		if c.GetName() == "production" {
			production = c.GetId()
		}
	}
	set := func(p person, required bool) error {
		_, err := appClient(srv, p).SetChannelApproval(ctx, req(&customerv1.SetChannelApprovalRequest{OrganizationId: org, AppId: s.app, ChannelId: production, ApprovalRequired: required}))
		return err
	}
	waiting := createDeployment(t, srv, s, s.update, "production", 10000)
	if waiting["state"] != "awaiting_approval" {
		t.Fatalf("production deployment with approval on = %v, want awaiting_approval", waiting["state"])
	}
	wantCode(t, "admin turning approval off", set(admin, false), connect.CodePermissionDenied)
	// No fresh sign-in needed (founder, 2026-12-25): the console confirms in a dialog.
	if err := set(staleCustomerSession(t, owner), false); err != nil {
		t.Fatalf("owner turning approval off: %v", err)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'channel.approval' AND outcome = 'success'"); n != 1 {
		t.Fatalf("channel approval audit events = %d, want 1", n)
	}
	got, err := deploymentClient(srv, owner).GetDeployment(ctx, req(&customerv1.GetDeploymentRequest{OrganizationId: org, AppId: s.app, DeploymentId: waiting["id"].(string)}))
	if err != nil || got.Msg.GetData().GetDeployment().GetState() != customerv1.DeploymentState_DEPLOYMENT_STATE_APPROVED {
		t.Fatalf("waiting deployment after approval off = %v, %v; want approved", got, err)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'deployment.approval_waived' AND outcome = 'success' AND target_id = $1", waiting["id"]); n != 1 {
		t.Fatalf("approval waived audit events = %d, want 1", n)
	}
	rollout(t, srv, s, waiting["id"].(string), 10000)

	d := createDeployment(t, srv, s, second, "production", 10000)
	if d["state"] != "approved" || d["approvalRequired"] == true {
		t.Fatalf("production deployment with approval off = %v, want approved without approval", d)
	}
	rollout(t, srv, s, d["id"].(string), 10000)

	if err := set(owner, true); err != nil {
		t.Fatal(err)
	}
	if d := createDeployment(t, srv, s, s.update, "production", 100); d["state"] != "awaiting_approval" {
		t.Fatalf("production deployment with approval back on = %v, want awaiting_approval", d["state"])
	}
	deps, err := deploymentClient(srv, owner).ListDeployments(ctx, req(&customerv1.ListDeploymentsRequest{OrganizationId: org, AppId: s.app}))
	if err != nil || deps.Msg.GetData().GetDeployments()[0].GetUpdateNumber() != 1 {
		t.Fatalf("newest deployment's update number = %v %v, want 1", deps, err)
	}
}

// staleCustomerSession is p with a new session whose IdP sign-in is an hour old.
func staleCustomerSession(t *testing.T, p person) person {
	t.Helper()
	token := randomSuffix() + randomSuffix() + randomSuffix()
	if err := authstore.NewIdentityStore(pool(t, customerURL)).InsertSession(context.Background(), p.ID, tokenHash(token), time.Now().Add(-time.Hour), time.Hour, time.Hour); err != nil {
		t.Fatal(err)
	}
	p.Token = token
	return p
}
