//go:build integration

package integration

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	adminv1 "github.com/sohantalukder/patchpilot/internal/gen/admin/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/admin/v1/adminv1connect"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/store/staffstore"
)

func financeClient(srv *httptest.Server, p person) adminv1connect.FinanceClient {
	return adminv1connect.NewFinanceClient(srv.Client(), srv.URL, connect.WithProtoJSON(),
		connect.WithInterceptors(withHeaders(staffOrigin, staffAccount.cookie+"="+p.Token)))
}

// TestStaffFinanceIsRoleGatedAndTwoPerson checks the staff finance view:
// only billing staff change plans, a version needs a second billing staff
// member with a fresh sign-in, published terms can't change even in the
// database, refusals are audited, and nothing shows payloads or identities.
func TestStaffFinanceIsRoleGatedAndTwoPerson(t *testing.T) {
	ctx := context.Background()
	srv, staff := customerServer(t), staffServer(t, "mfa")
	owner := newCustomer(t, "owner")
	org := newFreeOrgFor(t, orgClient(srv, owner), "Finance view").GetId()
	deliver(t, srv, "subscription.created", time.Now(), subscriptionJSON(paddleID("sub"), paddleID("ctm"), uuid.MustParse(org), setPrice(t, "starter"), "active", time.Now()))
	failed := deliver(t, srv, "adjustment.created", time.Now(), `{"id":"`+paddleID("adj")+`","transaction_id":"`+paddleID("txn")+`","action":"refund",
		"status":"approved","currency_code":"USD","totals":{"total":"900"},"updated_at":"2026-12-25T10:00:00Z"}`)

	billA, billB, sam, admin := newStaff(t, "bill-a"), newStaff(t, "bill-b"), newStaff(t, "support-sam"), newStaff(t, "staff-admin")
	for p, role := range map[*person]string{&billA: "billing", &billB: "billing", &sam: "support", &admin: "staff_admin"} {
		if _, err := pool(t, ownerURL).Exec(ctx, "INSERT INTO staff.role_assignments (identity_id, role) VALUES ($1, $2)", p.ID, role); err != nil {
			t.Fatal(err)
		}
	}

	_, err := financeClient(staff, sam).GetFinanceOverview(ctx, req(&adminv1.GetFinanceOverviewRequest{}))
	wantCode(t, "support reading finance", err, connect.CodePermissionDenied)
	var denied int
	if err := pool(t, ownerURL).QueryRow(ctx, "SELECT count(*) FROM staff.audit_events WHERE action = 'finance.overview' AND outcome = 'denied' AND actor_id = $1", sam.ID).Scan(&denied); err != nil || denied != 1 {
		t.Fatalf("denied audit = %d %v, want 1", denied, err)
	}
	ov, err := financeClient(staff, admin).GetFinanceOverview(ctx, req(&adminv1.GetFinanceOverviewRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range ov.Msg.GetData().GetSubscriptions() {
		found = found || (s.GetOrganizationId() == org && s.GetPlanCode() == "starter" && s.GetStatus() == "active")
	}
	if !found || ov.Msg.GetData().GetListPriceMrrCents() < 900 || ov.Msg.GetData().GetFailedEvents() < 1 {
		t.Fatalf("overview = %v, want this org on starter, MRR at least 900 and the failed refund", ov.Msg.GetData())
	}
	if raw := ov.Msg.String(); strings.Contains(raw, owner.Email) || strings.Contains(raw, "Finance view") {
		t.Fatalf("overview shows who the customer is: %s", raw)
	}
	_, err = financeClient(staff, admin).ProposePlan(ctx, req(&adminv1.ProposePlanRequest{Code: "pro", Name: "Pro", PriceCents: 3900, MaxApps: 20, MonthlyActivations: 100000, Seats: 10, RetentionDays: 90}))
	wantCode(t, "staff admin proposing a plan", err, connect.CodePermissionDenied)

	_, err = financeClient(staff, billA).ProposePlan(ctx, req(&adminv1.ProposePlanRequest{Code: "free", Name: "Free", PriceCents: 100, MaxApps: 2, MonthlyActivations: 5000, Seats: 1, RetentionDays: 7}))
	wantCode(t, "a priced free plan", err, connect.CodeInvalidArgument)
	draft, err := financeClient(staff, billA).ProposePlan(ctx, req(&adminv1.ProposePlanRequest{Code: "pro", Name: "Pro", PriceCents: 3900, MaxApps: 20, MonthlyActivations: 100000, Seats: 10, RetentionDays: 90}))
	if err != nil || draft.Msg.GetData().GetPlan().GetVersion() < 2 || draft.Msg.GetData().GetPlan().GetPublished() {
		t.Fatalf("propose = %v %v, want an unpublished version 2+", draft, err)
	}
	planID := draft.Msg.GetData().GetPlan().GetId()
	_, err = financeClient(staff, billA).ApprovePlan(ctx, req(&adminv1.ApprovePlanRequest{PlanId: planID}))
	wantCode(t, "approving your own proposal", err, connect.CodeFailedPrecondition)
	stale := staleStaffSession(t, billB)
	_, err = financeClient(staff, stale).ApprovePlan(ctx, req(&adminv1.ApprovePlanRequest{PlanId: planID}))
	wantCode(t, "approving with an old sign-in", err, connect.CodeFailedPrecondition)
	if _, err := financeClient(staff, billB).ApprovePlan(ctx, req(&adminv1.ApprovePlanRequest{PlanId: planID})); err != nil {
		t.Fatalf("second billing staff approving: %v", err)
	}
	_, err = financeClient(staff, billB).ApprovePlan(ctx, req(&adminv1.ApprovePlanRequest{PlanId: planID}))
	wantCode(t, "approving twice", err, connect.CodeInvalidArgument)
	plans, err := billingClient(srv, owner).ListPlans(ctx, req(&customerv1.ListPlansRequest{OrganizationId: org}))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range plans.Msg.GetData().GetPlans() {
		if p.GetCode() == "pro" && (p.GetPriceCents() != 3900 || p.GetVersion() < 2) {
			t.Fatalf("customers see pro = %v, want the new version", p)
		}
	}
	if b := getBilling(t, srv, owner, org); b.GetSubscription().GetPlan().GetCode() != "starter" || b.GetSubscription().GetPlan().GetVersion() != 1 {
		t.Fatalf("existing subscription after a new version = %v, want it to keep its version", b.GetSubscription().GetPlan())
	}

	if _, err := pool(t, adminURL).Exec(ctx, "UPDATE plans SET price_cents = 1 WHERE id = $1", planID); sqlState(err) != insufficientPrivilege {
		t.Fatalf("staff role changing a plan's price in the database: %v, want permission denied", err)
	}
	price := paddleID("pri")
	if _, err := financeClient(staff, billA).SetPlanPrice(ctx, req(&adminv1.SetPlanPriceRequest{PlanId: planID, ProviderPriceId: price})); err != nil {
		t.Fatalf("set price: %v", err)
	}
	_, err = financeClient(staff, billA).SetPlanPrice(ctx, req(&adminv1.SetPlanPriceRequest{PlanId: planID, ProviderPriceId: paddleID("pri")}))
	wantCode(t, "setting a price twice", err, connect.CodeNotFound)
	for _, stmt := range []string{"UPDATE plans SET provider_price_id = '" + paddleID("pri") + "' WHERE id = $1", "UPDATE plans SET status = 'draft', published_at = NULL WHERE id = $1"} {
		if _, err := pool(t, adminURL).Exec(ctx, stmt, planID); sqlState(err) != "23514" {
			t.Fatalf("%s: %v, want the plan trigger's check_violation", stmt, err)
		}
	}

	evs, err := financeClient(staff, billA).ListBillingEvents(ctx, req(&adminv1.ListBillingEventsRequest{Status: "failed"}))
	if err != nil || len(evs.Msg.GetData().GetEvents()) == 0 || evs.Msg.GetData().GetEvents()[0].GetError() == "" {
		t.Fatalf("failed events = %v %v", evs, err)
	}
	_, err = financeClient(staff, sam).RetryBillingEvent(ctx, req(&adminv1.RetryBillingEventRequest{EventId: failed}))
	wantCode(t, "support retrying an event", err, connect.CodePermissionDenied)
	if _, err := financeClient(staff, billA).RetryBillingEvent(ctx, req(&adminv1.RetryBillingEventRequest{EventId: failed})); err != nil {
		t.Fatal(err)
	}
	if st, _ := eventState(t, failed); st != "pending" {
		t.Fatalf("retried event = %s, want pending", st)
	}
	processEvent(t, failed)
	if st, _ := eventState(t, failed); st != "failed" {
		t.Fatalf("retried event whose transaction is still unknown = %s, want failed again", st)
	}
	if _, err := pool(t, adminURL).Exec(ctx, "SELECT payload FROM billing_events LIMIT 1"); sqlState(err) != insufficientPrivilege {
		t.Fatalf("staff role reading webhook payloads: %v, want permission denied", err)
	}
}

// staleStaffSession is p with a new session whose IdP sign-in is an hour old.
func staleStaffSession(t *testing.T, p person) person {
	t.Helper()
	token := randomSuffix() + randomSuffix() + randomSuffix()
	if err := staffstore.NewIdentityStore(pool(t, adminURL)).InsertSession(context.Background(), p.ID, tokenHash(token), time.Now().Add(-time.Hour), time.Hour, time.Hour); err != nil {
		t.Fatal(err)
	}
	p.Token = token
	return p
}
