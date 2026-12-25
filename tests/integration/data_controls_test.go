//go:build integration

package integration

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sohantalukder/patchpilot/internal/domain/webhooks"
	adminv1 "github.com/sohantalukder/patchpilot/internal/gen/admin/v1"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/platform/db"
)

// TestDataDeploymentsKeepDeploymentControls checks that the controls of
// ADR-0015, ADR-0021 and ADR-0026 hold for data deployments (ADR-0028 §6):
// a protected channel needs another member's approval, a staff hold stops
// delivery and the customer can't resume, and webhooks describe the
// revision. Data is not metered (§9): the usage ledger stays empty.
func TestDataDeploymentsKeepDeploymentControls(t *testing.T) {
	ctx := context.Background()
	srv, dl, staff := customerServer(t), deliveryServer(t), staffServer(t, "mfa")
	startWorker(t)
	owner, approver := newCustomer(t, "owner"), newCustomer(t, "approver")
	org := newOrgFor(t, orgClient(srv, owner), "Data controls").GetId()
	join(t, srv, owner, org, approver, customerv1.Role_ROLE_APPROVER)
	rcv := newReceiver(t)
	if _, err := webhooksClient(srv, owner).CreateWebhook(ctx, req(&customerv1.CreateWebhookRequest{OrganizationId: org, Url: rcv.URL,
		EventTypes: []string{webhooks.DeploymentPublished, webhooks.DeploymentHeld}})); err != nil {
		t.Fatal(err)
	}
	s := dataApp(t, srv, owner, org, newTrust(t))
	number, _ := signedData(t, srv, s, `{"theme":"dark"}`, nil)

	// Production is protected: the data deployment waits for someone else.
	dep := createDataDeployment(t, srv, s, number, "production", 10000)
	id := dep["id"].(string)
	if dep["state"] != "awaiting_approval" {
		t.Fatalf("data deployment on production = %v", dep)
	}
	if code, b := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments/"+id+"/steps", s.token, map[string]any{"action": "activate", "basisPoints": 100}); code != 409 {
		t.Fatalf("step before approval = %d %v", code, b)
	}
	got, err := deploymentClient(srv, approver).GetDeployment(ctx, req(&customerv1.GetDeploymentRequest{OrganizationId: org, AppId: s.app, DeploymentId: id}))
	if err != nil || got.Msg.GetData().GetDeployment().GetTrack() != customerv1.DeploymentTrack_DEPLOYMENT_TRACK_DATA ||
		got.Msg.GetData().GetDeployment().GetRevisionNumber() != int32(number) || !strings.Contains(got.Msg.GetData().GetApprovalRequest(), `"track":"data"`) {
		t.Fatalf("approver's view = %v, %v", got, err)
	}
	_, err = deploymentClient(srv, owner).DecideDeployment(ctx, req(&customerv1.DecideDeploymentRequest{OrganizationId: org, AppId: s.app, DeploymentId: id,
		ApprovalDigest: dep["approvalDigest"].(string), Approve: true}))
	wantCode(t, "the requester's person approving", err, connect.CodePermissionDenied)
	approve(t, srv, approver, s, dep)
	dataRollout(t, srv, s, id, 10000)
	if _, a, _ := dataCheck(t, dl, dataCheckBody(s, "production", "install-held-1", 0)); a["status"] != "data_available" {
		t.Fatalf("check after approval = %v", a)
	}

	// A staff hold pauses delivery; the customer can't resume it.
	ops, sup := newStaff(t, "ops-data"), newStaff(t, "support-data")
	for p, role := range map[*person]string{&ops: "operations", &sup: "support"} {
		if _, err := pool(t, ownerURL).Exec(ctx, "INSERT INTO staff.role_assignments (identity_id, role) VALUES ($1, $2)", p.ID, role); err != nil {
			t.Fatal(err)
		}
	}
	// Staff find data deployments in the support view, by revision number.
	g, err := staffSupportClient(staff, sup).RequestAccess(ctx, req(&adminv1.RequestAccessRequest{OrganizationId: org, Purpose: "Customer asked about a config rollout"}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := supportClient(srv, owner).ApproveGrant(ctx, req(&customerv1.ApproveGrantRequest{OrganizationId: org, GrantId: g.Msg.GetData().GetGrant().GetId(), Hours: 1})); err != nil {
		t.Fatal(err)
	}
	view, err := staffSupportClient(staff, sup).GetSupportView(ctx, req(&adminv1.GetSupportViewRequest{OrganizationId: org}))
	if err != nil || len(view.Msg.GetData().GetDeployments()) != 1 || view.Msg.GetData().GetDeployments()[0].GetRevisionNumber() != int32(number) ||
		view.Msg.GetData().GetDeployments()[0].GetId() != id {
		t.Fatalf("support view = %v, %v", view, err)
	}
	if _, err := incidentsClient(staff, ops).HoldDeployment(ctx, req(&adminv1.HoldDeploymentRequest{OrganizationId: org, DeploymentId: id,
		Reason: "Bad config value on production"})); err != nil {
		t.Fatalf("holding a data deployment: %v", err)
	}
	if _, a, _ := dataCheck(t, dl, dataCheckBody(s, "production", "install-held-2", 0)); a["status"] != "no_update" {
		t.Fatalf("check during a hold = %v", a)
	}
	if code, b := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments/"+id+"/resume", s.token, nil); code != 409 || !strings.Contains(fmt.Sprint(b["detail"]), "Bad config value") {
		t.Fatalf("customer resuming a held data deployment = %d %v", code, b)
	}

	// Webhooks: published and held, both naming the revision.
	if n := dispatch(t, rcv); n != 2 {
		t.Fatalf("dispatched %d webhook deliveries, want published and held", n)
	}
	for _, r := range rcv.take() {
		d, _ := r.event.Data["deployment"].(map[string]any)
		rev, _ := r.event.Data["revision"].(map[string]any)
		if d["id"] != id || d["track"] != "data" || rev["number"] != float64(number) || r.event.Data["update"] != nil {
			t.Fatalf("%s webhook data = %v", r.event.Type, r.event.Data)
		}
	}

	// Not metered: no ledger rows for data, and audit has the deployment's story.
	rollup(t)
	if n := countInOrg(t, org, "SELECT count(*) FROM usage_ledger"); n != 0 {
		t.Fatalf("usage ledger has %d rows for data deployments, want 0", n)
	}
	b := getBilling(t, srv, owner, org)
	if b.GetActivationsUsed() != 0 {
		t.Fatalf("activations used = %d after data deliveries, want 0", b.GetActivationsUsed())
	}
	actions := auditActions(t, uuid.MustParse(org), uuid.MustParse(id))
	for _, a := range []string{"deployment.create", "deployment.approve", "deployment.publish", "deployment.hold"} {
		if !strings.Contains(actions, a) {
			t.Errorf("audit for the data deployment %q lacks %s", actions, a)
		}
	}
}

// TestDataTablesIsolateTenants checks forced RLS on the new tables for every
// role that reads them: one organization never sees or writes another's
// schemas or revisions, and delivery-api reads only the columns it needs.
func TestDataTablesIsolateTenants(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	a, b := newCustomer(t, "a"), newCustomer(t, "b")
	orgA := newOrgFor(t, orgClient(srv, a), "Data A").GetId()
	orgB := newOrgFor(t, orgClient(srv, b), "Data B").GetId()
	sa := dataApp(t, srv, a, orgA, newTrust(t))
	signedData(t, srv, sa, `{}`, nil)
	sb := dataApp(t, srv, b, orgB, newTrust(t))
	signedData(t, srv, sb, `{}`, nil)

	for _, role := range []string{customerURL, deliveryURL} {
		err := db.InTenantTx(ctx, pool(t, role), uuid.MustParse(orgA), func(tx pgx.Tx) error {
			for _, q := range []string{"SELECT count(*) FROM data_schemas WHERE org_id = $1", "SELECT count(*) FROM data_revisions WHERE org_id = $1"} {
				var n int
				if err := tx.QueryRow(ctx, strings.Replace(q, "count(*)", "count(id)", 1), orgB).Scan(&n); err != nil {
					return err
				}
				if n != 0 {
					t.Errorf("%s: tenant A sees %d of tenant B's rows (%s)", role, n, q)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	err := db.InTenantTx(ctx, pool(t, customerURL), uuid.MustParse(orgA), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO data_schemas (org_id, app_id, name, major, keys, created_by_type, created_by)
			VALUES ($1, $2, 'stolen', 1, '[]', 'identity', $3)`, orgB, sb.app, b.ID)
		return err
	})
	if sqlState(err) != "42501" {
		t.Fatalf("tenant A writing a schema for tenant B: %v, want an RLS violation", err)
	}
	err = db.InTenantTx(ctx, pool(t, deliveryURL), uuid.MustParse(orgA), func(tx pgx.Tx) error {
		var keys string
		return tx.QueryRow(ctx, "SELECT keys::text FROM data_schemas LIMIT 1").Scan(&keys)
	})
	if sqlState(err) != insufficientPrivilege {
		t.Fatalf("delivery-api reading schema keys: %v, want permission denied", err)
	}
	err = db.InTenantTx(ctx, pool(t, deliveryURL), uuid.MustParse(orgA), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE data_revisions SET status = 'draft'")
		return err
	})
	if sqlState(err) != insufficientPrivilege {
		t.Fatalf("delivery-api updating revisions: %v, want permission denied", err)
	}
	var n int
	if err := pool(t, adminURL).QueryRow(ctx, "SELECT count(*) FROM data_revisions").Scan(&n); err != nil || n != 0 {
		t.Fatalf("admin-api without a support grant sees %d revisions (%v), want 0", n, err)
	}
	_, err = dataClient(srv, b).GetRevision(ctx, req(&customerv1.GetRevisionRequest{OrganizationId: orgA, AppId: sa.app, Number: 1}))
	wantCode(t, "another organization's member reading a revision", err, connect.CodeNotFound)
	if code, body := rest(t, srv, "GET", revisionPath(sa, 1), sb.token, nil); code != 404 {
		t.Fatalf("another organization's token reading a revision = %d %v", code, body)
	}
}
