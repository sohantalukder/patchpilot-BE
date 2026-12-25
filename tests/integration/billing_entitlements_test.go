//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/platform/db"
)

// TestFreePlanLimitsAppsSeatsAndAnalytics checks server-side entitlements:
// apps and seats are refused past the plan, approvers never take a seat,
// analytics reads stop at the plan's window, and a bigger plan lifts the limits.
func TestFreePlanLimitsAppsSeatsAndAnalytics(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	owner, dev, approver, payer := newCustomer(t, "owner"), newCustomer(t, "dev"), newCustomer(t, "approver"), newCustomer(t, "payer")
	qa, viewer := newCustomer(t, "qa"), newCustomer(t, "viewer")
	org := newFreeOrgFor(t, orgClient(srv, owner), "Free tier").GetId()
	app := newApp(t, srv, owner, org, slugFor("free")).GetId()
	newApp(t, srv, owner, org, slugFor("free"))
	_, err := appClient(srv, owner).CreateApp(ctx, req(&customerv1.CreateAppRequest{OrganizationId: org, Name: "Third", Slug: slugFor("free"),
		Platforms: []*customerv1.AppPlatform{{Platform: customerv1.Platform_PLATFORM_ANDROID, StoreId: "com.example.third"}}}))
	wantCode(t, "a third app on Free", err, connect.CodeAborted)
	if err == nil || !strings.Contains(err.Error(), "2 apps") {
		t.Fatalf("third app error = %v, want it to name the limit", err)
	}

	join(t, srv, owner, org, qa, customerv1.Role_ROLE_QA)
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	_, err = orgClient(srv, owner).CreateInvitation(ctx, req(&customerv1.CreateInvitationRequest{OrganizationId: org, Email: dev.Email, Role: customerv1.Role_ROLE_DEVELOPER}))
	wantCode(t, "a fourth seat on Free", err, connect.CodeAborted)
	approverID := join(t, srv, owner, org, approver, customerv1.Role_ROLE_APPROVER)
	_, err = orgClient(srv, owner).ChangeMemberRole(ctx, req(&customerv1.ChangeMemberRoleRequest{OrganizationId: org, MemberId: approverID, Role: customerv1.Role_ROLE_DEVELOPER}))
	wantCode(t, "turning the approver into a developer on Free", err, connect.CodeAborted)

	b := getBilling(t, srv, owner, org)
	if b.GetPlan().GetCode() != "free" || b.GetSubscription() != nil || b.GetAppsUsed() != 2 || b.GetSeatsUsed() != 3 || !b.GetCheckoutAvailable() {
		t.Fatalf("free billing = %+v", b)
	}
	_, err = billingClient(srv, approver).GetBilling(ctx, req(&customerv1.GetBillingRequest{OrganizationId: org}))
	wantCode(t, "an approver reading billing", err, connect.CodePermissionDenied)
	plans, err := billingClient(srv, approver).ListPlans(ctx, req(&customerv1.ListPlansRequest{OrganizationId: org}))
	if err != nil || len(plans.Msg.GetData().GetPlans()) != 4 || plans.Msg.GetData().GetPlans()[0].GetCode() != "free" {
		t.Fatalf("plans for any member = %v %v, want the 4 seeded plans, free first", plans, err)
	}

	use, err := analyticsClient(srv, owner).GetAppUsage(ctx, req(&customerv1.GetAppUsageRequest{OrganizationId: org, AppId: app, Days: 30}))
	if err != nil || use.Msg.GetData().GetRetainedDays() != 7 {
		t.Fatalf("free usage window = %v %v, want 7 retained days", use, err)
	}

	onPlan(t, uuid.MustParse(org), "pro")
	newApp(t, srv, owner, org, slugFor("free"))
	join(t, srv, owner, org, dev, customerv1.Role_ROLE_DEVELOPER)
	join(t, srv, owner, org, payer, customerv1.Role_ROLE_BILLING)
	if b := getBilling(t, srv, payer, org); b.GetPlan().GetCode() != "pro" || b.GetSeatsUsed() != 5 || b.GetAppsUsed() != 3 {
		t.Fatalf("pro billing read by a billing member = %+v", b)
	}
	use, err = analyticsClient(srv, owner).GetAppUsage(ctx, req(&customerv1.GetAppUsageRequest{OrganizationId: org, AppId: app, Days: 30}))
	if err != nil || use.Msg.GetData().GetRetainedDays() != 90 {
		t.Fatalf("pro usage window = %v %v, want 90", use, err)
	}
}

// TestLapsedPlanAndQuotaNeverStopValidUpdates checks the P8 gate's
// "canceled subscription preserves valid existing update and emergency
// rollback": after a cancel and a month over quota, devices still get the
// active update, new updates wait, a rollback and a withdraw still publish.
func TestLapsedPlanAndQuotaNeverStopValidUpdates(t *testing.T) {
	srv, dl := customerServer(t), deliveryServer(t)
	startWorker(t)
	owner := newCustomer(t, "owner")
	org := newFreeOrgFor(t, orgClient(srv, owner), "Lapsed").GetId()
	orgID := uuid.MustParse(org)
	sub, ctm, pro := paddleID("sub"), paddleID("ctm"), setPrice(t, "pro")
	deliver(t, srv, "subscription.created", time.Now(), subscriptionJSON(sub, ctm, orgID, pro, "active", time.Now()))
	if got := getBilling(t, srv, owner, org).GetPlan().GetCode(); got != "pro" {
		t.Fatalf("plan after subscribing = %s, want pro", got)
	}

	s := shipApp(t, srv, owner, org, newTrust(t), 1)
	v1 := s.update
	d1 := createDeployment(t, srv, s, v1, "staging", 10000)
	rollout(t, srv, s, d1["id"].(string), 10000)
	v2, _, _ := signedUpdate(t, srv, s, "v2", 1)
	d2 := createDeployment(t, srv, s, v2, "staging", 10000)
	rollout(t, srv, s, d2["id"].(string), 10000)
	v3, _, _ := signedUpdate(t, srv, s, "v3", 1)

	deliver(t, srv, "subscription.canceled", time.Now(), subscriptionJSON(sub, ctm, orgID, pro, "canceled", time.Now().Add(time.Second)))
	if b := getBilling(t, srv, owner, org); b.GetPlan().GetCode() != "free" || b.GetSubscription().GetStatus() != "canceled" {
		t.Fatalf("after cancel: plan %s status %s, want free and canceled", b.GetPlan().GetCode(), b.GetSubscription().GetStatus())
	}

	fillLedger(t, orgID, s, v1, 5001, 24*time.Hour)
	b := getBilling(t, srv, owner, org)
	if b.GetActivationsUsed() != 5001 || b.GetOverLimitTime() == nil || !b.GetRestrictTime().AsTime().After(time.Now()) {
		t.Fatalf("one day over Free = used %d over %v restrict %v, want inside the 7-day grace", b.GetActivationsUsed(), b.GetOverLimitTime(), b.GetRestrictTime())
	}
	inGrace := createDeployment(t, srv, s, v3, "staging", 100)

	fillLedger(t, orgID, s, v1, 5001, 9*24*time.Hour)
	if b := getBilling(t, srv, owner, org); b.GetRestrictTime().AsTime().After(time.Now()) {
		t.Fatalf("passed 9 days ago: restrict %v, want in the past", b.GetRestrictTime())
	}
	code, body := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments", s.token, map[string]any{"updateId": v3, "channel": "staging", "maxBasisPoints": 100})
	if code != 409 || !strings.Contains(body["detail"].(string), "rollbacks") {
		t.Fatalf("new update over quota = %d %v, want 409 naming what still works", code, body)
	}
	if _, a, _ := check(t, dl, checkBody(s, "staging", "install-lapsed", 0)); a["status"] != "update_available" {
		t.Fatalf("device check after cancel and over quota = %v, want the active update", a["status"])
	}
	if code, b := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments/"+d2["id"].(string)+"/pause", s.token, nil); code != 200 || b["state"] != "paused" {
		t.Fatalf("pause over quota = %d %v", code, b)
	}
	if code, b := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments/"+d2["id"].(string)+"/resume", s.token, nil); code != 200 {
		t.Fatalf("resume over quota = %d %v", code, b)
	}
	back := createDeployment(t, srv, s, v1, "staging", 10000)
	rollout(t, srv, s, back["id"].(string), 10000)
	step, payload := prepare(t, srv, s, back["id"].(string), map[string]any{"action": "withdraw"})
	if code, b := publish(t, srv, s, back["id"].(string), step, payload, s.keys.deploy); code != 200 {
		t.Fatalf("withdraw over quota = %d %v", code, b)
	}
	if inGrace["state"] != "approved" {
		t.Fatalf("deployment created in the grace = %v", inGrace["state"])
	}
}

// fillLedger adds n activations recorded age ago in this month, through the worker's role.
func fillLedger(t *testing.T, org uuid.UUID, s *shipped, update string, n int, age time.Duration) {
	t.Helper()
	ctx := context.Background()
	err := db.InTenantTx(ctx, pool(t, workerURL), org, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO usage_ledger (org_id, app_id, installation_id, update_id, month, recorded_at)
			SELECT $1, $2, 'bulk-' || $5 || '-' || g, $3, date_trunc('month', now() AT TIME ZONE 'UTC')::date, now() - make_interval(secs => $4)
			FROM generate_series(1, $6::int) g`, org, s.app, update, age.Seconds(), randomSuffix(), n)
		return err
	})
	if err != nil {
		t.Fatalf("fill ledger: %v", err)
	}
}
