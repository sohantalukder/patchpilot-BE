//go:build integration

package integration

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/worker"
)

// TestWebhooksAreVerifiedAndStoredOnce checks the webhook door: only a
// current Paddle signature over the exact body is accepted, a replay stores
// nothing new, and bodies are bounded.
func TestWebhooksAreVerifiedAndStoredOnce(t *testing.T) {
	srv := customerServer(t)
	_, body := event("subscription.created", time.Now(), `{"id":"x"}`)
	for name, res := range map[string]*http.Response{
		"wrong secret":   postWebhook(t, srv, body, time.Now(), "pdl_ntfset_someone_else"),
		"old signature":  postWebhook(t, srv, body, time.Now().Add(-10*time.Minute), webhookSecret),
		"future":         postWebhook(t, srv, body, time.Now().Add(10*time.Minute), webhookSecret),
		"signed garbage": postWebhook(t, srv, `{"event_id":"evt_1"}`, time.Now(), webhookSecret),
		"too large":      postWebhook(t, srv, `{"pad":"`+strings.Repeat("a", 1<<20)+`"}`, time.Now(), webhookSecret),
	} {
		want := map[string]int{"signed garbage": 400, "too large": 413}[name]
		if want == 0 {
			want = 401
		}
		if res.StatusCode != want {
			t.Errorf("%s: %d, want %d", name, res.StatusCode, want)
		}
	}
	unsigned, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/billing/paddle/webhook", strings.NewReader(body))
	if res, err := http.DefaultClient.Do(unsigned); err != nil || res.StatusCode != 401 {
		t.Errorf("no signature: %v %v, want 401", res, err)
	}

	id, body := event("subscription.created", time.Now(), `{"id":"x"}`)
	for i := range 3 {
		if res := postWebhook(t, srv, body, time.Now(), webhookSecret); res.StatusCode != 200 {
			t.Fatalf("delivery %d: %d", i, res.StatusCode)
		}
	}
	var n int
	if err := pool(t, workerURL).QueryRow(context.Background(), "SELECT count(*) FROM billing_events WHERE event_id = $1", id).Scan(&n); err != nil || n != 1 {
		t.Fatalf("stored copies = %d %v, want 1", n, err)
	}
	processEvent(t, id)
	processEvent(t, id)

	sim := strings.Replace(body, `"event_id":"evt_`, `"event_id":"ntfsimevt_`, 1)
	if res := postWebhook(t, srv, sim, time.Now(), webhookSecret); res.StatusCode != 200 {
		t.Errorf("simulated event on the sandbox: %d, want 200", res.StatusCode)
	}
	if st, reason := eventState(t, id); st != "failed" || !strings.Contains(reason, "subscription id") {
		t.Fatalf("unusable subscription = %s %q, want failed naming the field", st, reason)
	}
}

// TestSubscriptionLifecycleFromWebhooks covers the P8 gate's sandbox cases
// against Paddle-shaped events: subscribe, renew, change plan, failed payment
// and grace, refund, cancel; duplicates and out-of-order events; who may
// start paid actions; invoices; and reconciliation.
func TestSubscriptionLifecycleFromWebhooks(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	owner, admin, viewer, stranger := newCustomer(t, "owner"), newCustomer(t, "admin"), newCustomer(t, "viewer"), newCustomer(t, "stranger")
	org := newFreeOrgFor(t, orgClient(srv, owner), "Lifecycle").GetId()
	orgID := uuid.MustParse(org)
	onPlan(t, orgID, "business") // room for the team; replaced by the real subscription below
	join(t, srv, owner, org, admin, customerv1.Role_ROLE_ADMIN)
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	otherOrg := newOrgFor(t, orgClient(srv, stranger), "Other").GetId()
	pro, business := setPrice(t, "pro"), setPrice(t, "business")
	clearSubscription(t, orgID)

	// Who may start a checkout.
	_, err := billingClient(srv, viewer).StartCheckout(ctx, req(&customerv1.StartCheckoutRequest{OrganizationId: org, PlanCode: "pro"}))
	wantCode(t, "viewer checkout", err, connect.CodePermissionDenied)
	_, err = billingClient(srv, admin).StartCheckout(ctx, req(&customerv1.StartCheckoutRequest{OrganizationId: org, PlanCode: "pro"}))
	wantCode(t, "admin checkout (read-only on billing)", err, connect.CodePermissionDenied)
	_, err = billingClient(srv, owner).StartCheckout(ctx, req(&customerv1.StartCheckoutRequest{OrganizationId: org, PlanCode: "free"}))
	wantCode(t, "checkout for the free plan", err, connect.CodeInvalidArgument)
	_, err = billingClient(srv, stranger).StartCheckout(ctx, req(&customerv1.StartCheckoutRequest{OrganizationId: org, PlanCode: "pro"}))
	wantCode(t, "stranger checkout", err, connect.CodeNotFound)
	co, err := billingClient(srv, owner).StartCheckout(ctx, req(&customerv1.StartCheckoutRequest{OrganizationId: org, PlanCode: "pro"}))
	if err != nil || !strings.HasPrefix(co.Msg.GetData().GetCheckoutUrl(), "https://pay.example.test/") {
		t.Fatalf("checkout = %v %v", co, err)
	}
	if !slices.Contains(paddleAPI.orgs(), org) {
		t.Fatal("checkout didn't put the organization in custom_data")
	}
	if got := getBilling(t, srv, owner, org).GetPlan().GetCode(); got != "free" {
		t.Fatalf("plan right after checkout = %s, want free until Paddle's webhook", got)
	}

	// Subscribe, with a duplicate and a late, older event.
	sub, ctm := paddleID("sub"), paddleID("ctm")
	t0 := time.Now().Add(-time.Hour)
	created := subscriptionJSON(sub, ctm, orgID, pro, "active", t0)
	id := deliver(t, srv, "subscription.created", t0, created)
	if res := postWebhook(t, srv, mustEvent(t, id, "subscription.created", t0, created), time.Now(), webhookSecret); res.StatusCode != 200 {
		t.Fatalf("duplicate delivery = %d", res.StatusCode)
	}
	b := getBilling(t, srv, owner, org)
	if b.GetPlan().GetCode() != "pro" || b.GetSubscription().GetStatus() != "active" || b.GetSubscription().GetPeriodEnd() == nil {
		t.Fatalf("after subscribing = %+v", b.GetSubscription())
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'billing.subscription.active' AND actor_type = 'system'"); n != 1 {
		t.Fatalf("subscription audit events = %d, want 1", n)
	}
	deliver(t, srv, "subscription.updated", t0.Add(-time.Minute), subscriptionJSON(sub, ctm, orgID, pro, "canceled", t0.Add(-time.Minute)))
	if got := getBilling(t, srv, owner, org).GetSubscription().GetStatus(); got != "active" {
		t.Fatalf("after an older out-of-order event = %s, want active", got)
	}
	_, err = billingClient(srv, owner).StartCheckout(ctx, req(&customerv1.StartCheckoutRequest{OrganizationId: org, PlanCode: "business"}))
	wantCode(t, "second checkout while subscribed", err, connect.CodeAborted)

	// Change plan: the RPC asks Paddle; the plan moves only with the webhook.
	if _, err := billingClient(srv, owner).ChangePlan(ctx, req(&customerv1.ChangePlanRequest{OrganizationId: org, PlanCode: "business"})); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(paddleAPI.planChanges(), sub+":"+business) {
		t.Fatalf("plan changes sent = %v", paddleAPI.planChanges())
	}
	t1 := t0.Add(time.Minute)
	deliver(t, srv, "subscription.updated", t1, subscriptionJSON(sub, ctm, orgID, business, "active", t1))
	if got := getBilling(t, srv, owner, org).GetPlan().GetCode(); got != "business" {
		t.Fatalf("after the change webhook = %s, want business", got)
	}

	// Renewal: a paid transaction (an invoice) and the next period.
	txn := paddleID("txn")
	deliver(t, srv, "transaction.completed", t1, fmt.Sprintf(`{"id":%q,"status":"completed","subscription_id":%q,"custom_data":null,
		"currency_code":"USD","invoice_number":"2026-1","billed_at":%q,"updated_at":%q,"details":{"totals":{"grand_total":"9900"}}}`,
		txn, sub, t1.Format(time.RFC3339), t1.Format(time.RFC3339)))
	inv := getBilling(t, srv, owner, org).GetInvoices()
	if len(inv) != 1 || inv[0].GetTotalMinor() != 9900 || inv[0].GetNumber() != "2026-1" {
		t.Fatalf("invoices = %v", inv)
	}
	link, err := billingClient(srv, owner).GetInvoiceLink(ctx, req(&customerv1.GetInvoiceLinkRequest{OrganizationId: org, InvoiceId: txn}))
	if err != nil || link.Msg.GetData().GetInvoiceUrl() == "" {
		t.Fatalf("invoice link = %v %v", link, err)
	}
	_, err = billingClient(srv, stranger).GetInvoiceLink(ctx, req(&customerv1.GetInvoiceLinkRequest{OrganizationId: otherOrg, InvoiceId: txn}))
	wantCode(t, "another organization's invoice", err, connect.CodeNotFound)
	_, err = billingClient(srv, viewer).GetInvoiceLink(ctx, req(&customerv1.GetInvoiceLinkRequest{OrganizationId: org, InvoiceId: txn}))
	wantCode(t, "viewer reading an invoice", err, connect.CodePermissionDenied)

	// Refund.
	refund := deliver(t, srv, "adjustment.created", t1, fmt.Sprintf(`{"id":%q,"transaction_id":%q,"action":"refund","status":"approved",
		"currency_code":"USD","totals":{"total":"9900"},"updated_at":%q}`, paddleID("adj"), txn, t1.Format(time.RFC3339)))
	if st, _ := eventState(t, refund); st != "processed" {
		t.Fatalf("refund event = %s", st)
	}
	if got := getBilling(t, srv, owner, org).GetPlan().GetCode(); got != "business" {
		t.Fatalf("plan after a refund = %s, want unchanged (cancellation comes as its own event)", got)
	}

	// Failed payment: past due keeps the plan through the grace, then Free.
	t2 := t1.Add(time.Minute)
	deliver(t, srv, "subscription.past_due", t2, subscriptionJSON(sub, ctm, orgID, business, "past_due", t2))
	b = getBilling(t, srv, owner, org)
	if b.GetPlan().GetCode() != "business" || b.GetSubscription().GetGraceEnd() == nil || b.GetSubscription().GetGraceEnd().AsTime().Before(time.Now().Add(13*24*time.Hour)) {
		t.Fatalf("past due = plan %s grace %v, want business with 14 days", b.GetPlan().GetCode(), b.GetSubscription().GetGraceEnd())
	}
	backdatePastDue(t, orgID, 15*24*time.Hour)
	if got := getBilling(t, srv, owner, org).GetPlan().GetCode(); got != "free" {
		t.Fatalf("15 days past due = %s, want free", got)
	}
	t3 := t2.Add(time.Minute)
	deliver(t, srv, "subscription.updated", t3, subscriptionJSON(sub, ctm, orgID, business, "active", t3))
	if b := getBilling(t, srv, owner, org); b.GetPlan().GetCode() != "business" || b.GetSubscription().GetGraceEnd() != nil {
		t.Fatalf("paid again = %+v", b.GetSubscription())
	}

	// Reconciliation reads Paddle's current state and applies only what is newer.
	t5 := t3.Add(30 * time.Second)
	paddleAPI.setSubscription(sub, subscriptionJSON(sub, ctm, orgID, pro, "active", t5))
	if checked, err := worker.Reconcile(ctx, pool(t, workerURL), testPaddle(t), slog.New(slog.NewTextHandler(io.Discard, nil))); checked == 0 {
		t.Fatalf("reconcile checked nothing: %v", err) // other tests' subscriptions aren't in the fake, so err may be set
	}
	if got := getBilling(t, srv, owner, org).GetPlan().GetCode(); got != "pro" {
		t.Fatalf("after reconciling a plan change Paddle reported = %s, want pro", got)
	}

	// Portal and cancel.
	portal, err := billingClient(srv, owner).OpenBillingPortal(ctx, req(&customerv1.OpenBillingPortalRequest{OrganizationId: org}))
	if err != nil || portal.Msg.GetData().GetPortalUrl() == "" || !slices.Contains(paddleAPI.portalCustomers(), ctm) {
		t.Fatalf("portal = %v %v", portal, err)
	}
	t4 := t3.Add(time.Minute)
	deliver(t, srv, "subscription.canceled", t4, subscriptionJSON(sub, ctm, orgID, pro, "canceled", t4))
	if b := getBilling(t, srv, owner, org); b.GetPlan().GetCode() != "free" || b.GetSubscription().GetStatus() != "canceled" {
		t.Fatalf("after cancel = plan %s status %s", b.GetPlan().GetCode(), b.GetSubscription().GetStatus())
	}

	// Events that can't be applied are failed for staff, never half-applied.
	for name, data := range map[string]string{
		"unknown price":        subscriptionJSON(paddleID("sub"), ctm, orgID, paddleID("pri"), "active", time.Now()),
		"unknown organization": subscriptionJSON(paddleID("sub"), ctm, uuid.New(), pro, "active", time.Now()),
		"moving between orgs":  subscriptionJSON(sub, ctm, uuid.MustParse(otherOrg), pro, "active", time.Now()),
	} {
		id := deliver(t, srv, "subscription.updated", time.Now(), data)
		if st, reason := eventState(t, id); st != "failed" || reason == "" {
			t.Errorf("%s: %s %q, want failed with a reason", name, st, reason)
		}
	}
	if got := getBilling(t, srv, stranger, otherOrg).GetSubscription().GetStatus(); got != "active" && got != "" {
		t.Fatalf("other organization's subscription = %q", got)
	}
	if id := deliver(t, srv, "customer.updated", time.Now(), `{"id":"ctm_x"}`); func() string { s, _ := eventState(t, id); return s }() != "ignored" {
		t.Fatal("an unused event type wasn't ignored")
	}
}

// mustEvent rebuilds the body of an event with a known ID, for a duplicate delivery.
func mustEvent(t *testing.T, id, eventType string, occurred time.Time, data string) string {
	t.Helper()
	return fmt.Sprintf(`{"event_id":%q,"event_type":%q,"occurred_at":%q,"notification_id":"ntf_x","data":%s}`,
		id, eventType, occurred.UTC().Format(time.RFC3339Nano), data)
}

func clearSubscription(t *testing.T, org uuid.UUID) {
	t.Helper()
	if err := execInTenant(pool(t, ownerURL), org, "DELETE FROM subscriptions WHERE org_id = $1", org); err != nil {
		t.Fatal(err)
	}
}

func backdatePastDue(t *testing.T, org uuid.UUID, age time.Duration) {
	t.Helper()
	if err := execInTenant(pool(t, workerURL), org, "UPDATE subscriptions SET past_due_since = now() - make_interval(secs => $2) WHERE org_id = $1", org, age.Seconds()); err != nil {
		t.Fatal(err)
	}
}

func (f *fakePaddle) orgs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.checkoutOrgs)
}

func (f *fakePaddle) planChanges() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.changes)
}

func (f *fakePaddle) portalCustomers() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.portals)
}

func (f *fakePaddle) setSubscription(id, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.subscriptions[id] = body
}
