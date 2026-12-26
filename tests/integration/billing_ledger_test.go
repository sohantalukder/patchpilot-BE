//go:build integration

package integration

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
)

func billingClient(srv *httptest.Server, p person) customerv1connect.BillingClient {
	return customerv1connect.NewBillingClient(srv.Client(), srv.URL, connect.WithProtoJSON(),
		connect.WithInterceptors(withHeaders(customerOrigin, customerAccount.cookie+"="+p.Token)))
}

func getBilling(t *testing.T, srv *httptest.Server, p person, org string) *customerv1.GetBillingData {
	t.Helper()
	res, err := billingClient(srv, p).GetBilling(context.Background(), req(&customerv1.GetBillingRequest{OrganizationId: org}))
	if err != nil {
		t.Fatalf("get billing: %v", err)
	}
	return res.Msg.GetData()
}

// TestLedgerBillsEachHealthyActivationOnce checks the P8 gate's "validated
// ledger and no double counting": one activation per installation and
// update, ever; retries, repeats, recomputes, failed and rolled-back updates
// and updates never published add nothing; deleting raw events keeps the record.
func TestLedgerBillsEachHealthyActivationOnce(t *testing.T) {
	ctx := context.Background()
	srv, dl := customerServer(t), deliveryServer(t)
	startWorker(t)
	owner, stranger, dev := newCustomer(t, "owner"), newCustomer(t, "stranger"), newCustomer(t, "dev")
	org := newOrgFor(t, orgClient(srv, owner), "Ledger").GetId()
	join(t, srv, owner, org, dev, customerv1.Role_ROLE_DEVELOPER)
	otherOrg := newOrgFor(t, orgClient(srv, stranger), "Other ledger").GetId()
	s := shipApp(t, srv, owner, org, newTrust(t), 1)
	dep := createDeployment(t, srv, s, s.update, "staging", 10000)
	rollout(t, srv, s, dep["id"].(string), 10000)
	unpublished, _, _ := signedUpdate(t, srv, s, "v2", 1)
	now := time.Now()

	healthyA := eventBatch(s, "install-led-a", ev("update_started", s.update, now, ""), ev("update_healthy", s.update, now, ""))
	recorded(t, dl, healthyA, 2)
	recorded(t, dl, healthyA, 0) // a retried batch
	recorded(t, dl, eventBatch(s, "install-led-a", ev("update_healthy", s.update, now.Add(-24*time.Hour), "")), 1)
	recorded(t, dl, eventBatch(s, "install-led-b", ev("update_started", s.update, now, ""), ev("update_rolled_back", s.update, now, "unhealthy")), 2)
	recorded(t, dl, eventBatch(s, "install-led-c", ev("update_download_failed", s.update, now, "network")), 1)
	recorded(t, dl, eventBatch(s, "install-led-d", ev("update_healthy", unpublished, now, "")), 1)
	rollup(t)

	b := getBilling(t, srv, owner, org)
	if b.GetActivationsUsed() != 1 || b.GetPlan().GetCode() != "business" || b.GetMonth() != now.UTC().Format("2006-01") {
		t.Fatalf("billing after one healthy installation = used %d plan %s month %s, want 1 business %s",
			b.GetActivationsUsed(), b.GetPlan().GetCode(), b.GetMonth(), now.UTC().Format("2006-01"))
	}
	if h := b.GetHistory(); len(h) != 1 || h[0].GetActivations() != 1 {
		t.Fatalf("history = %v, want this month with 1", h)
	}

	recorded(t, dl, eventBatch(s, "install-led-e", ev("update_healthy", s.update, now, "")), 1)
	recorded(t, dl, eventBatch(s, "install-led-a", ev("session_start", s.update, now, "")), 1) // marks today dirty again
	rollup(t)
	if got := getBilling(t, srv, owner, org).GetActivationsUsed(); got != 2 {
		t.Fatalf("after a second installation and a recompute: used %d, want 2", got)
	}

	if _, err := analyticsClient(srv, owner).DeleteInstallationData(ctx, req(&customerv1.DeleteInstallationDataRequest{
		OrganizationId: org, AppId: s.app, InstallationId: "install-led-a"})); err != nil {
		t.Fatal(err)
	}
	rollup(t)
	if got := getBilling(t, srv, owner, org).GetActivationsUsed(); got != 2 {
		t.Fatalf("after deleting an installation's events: used %d, want 2 (the billing record stays)", got)
	}
	use, err := billingClient(srv, dev).GetUsage(ctx, req(&customerv1.GetUsageRequest{OrganizationId: org}))
	if err != nil || use.Msg.GetData().GetActivationsUsed() != 2 || len(use.Msg.GetData().GetByApp()) != 1 ||
		use.Msg.GetData().GetByApp()[0].GetAppId() != s.app || use.Msg.GetData().GetResetTime() == nil {
		t.Fatalf("usage read by a developer = %v %v, want 2 activations on this app and a reset time", use, err)
	}
	var perDay int64
	for _, d := range use.Msg.GetData().GetByDay() {
		if d.GetDay()[:7] != now.UTC().Format("2006-01") {
			t.Fatalf("a day outside this month: %v", d)
		}
		perDay += d.GetActivations()
	}
	if perDay != 2 {
		t.Fatalf("activations per day add up to %d, want 2", perDay)
	}
	_, err = billingClient(srv, dev).GetBilling(ctx, req(&customerv1.GetBillingRequest{OrganizationId: org}))
	wantCode(t, "a developer reading invoices and the subscription", err, connect.CodePermissionDenied)
	_, err = billingClient(srv, stranger).GetUsage(ctx, req(&customerv1.GetUsageRequest{OrganizationId: org}))
	wantCode(t, "a stranger reading usage", err, connect.CodeNotFound)
	if got := countInOrg(t, org, "SELECT count(*) FROM usage_ledger WHERE update_id = $1", unpublished); got != 0 {
		t.Fatalf("ledger rows for an unpublished update = %d, want 0", got)
	}
	if got := getBilling(t, srv, stranger, otherOrg).GetActivationsUsed(); got != 0 {
		t.Fatalf("another organization's usage = %d, want 0", got)
	}
	_, err = billingClient(srv, stranger).GetBilling(ctx, req(&customerv1.GetBillingRequest{OrganizationId: org}))
	wantCode(t, "a stranger reading billing", err, connect.CodeNotFound)
}
