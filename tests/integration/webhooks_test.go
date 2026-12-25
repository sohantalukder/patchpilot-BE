//go:build integration

package integration

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/webhooks"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/worker"
)

// TestAlertWebhooks covers P9.6 (ADR-0026): who manages endpoints, the URL
// guard, the secret shown once and stored sealed, signed deliveries for a
// deployment state change, a guardrail pause and quota thresholds, capped
// retries, the delivery log, redelivery with the same event ID, rotation and audit.
func TestAlertWebhooks(t *testing.T) {
	ctx := context.Background()
	srv, dl := customerServer(t), deliveryServer(t)
	startWorker(t)
	owner, admin, dev, stranger := newCustomer(t, "owner"), newCustomer(t, "admin"), newCustomer(t, "dev"), newCustomer(t, "stranger")
	org := newOrgFor(t, orgClient(srv, owner), "Hooks").GetId()
	join(t, srv, owner, org, admin, customerv1.Role_ROLE_ADMIN)
	join(t, srv, owner, org, dev, customerv1.Role_ROLE_DEVELOPER)
	strangerOrg := newOrgFor(t, orgClient(srv, stranger), "Other hooks").GetId()
	rcv := newReceiver(t)
	types := []string{webhooks.DeploymentPublished, webhooks.DeploymentPaused, webhooks.GuardrailPaused, webhooks.QuotaThreshold}
	create := func(p person, orgID, url string) (*connect.Response[customerv1.CreateWebhookResponse], error) {
		return webhooksClient(srv, p).CreateWebhook(ctx, req(&customerv1.CreateWebhookRequest{OrganizationId: orgID, Url: url, EventTypes: types}))
	}

	// Who may manage endpoints, and which URLs are refused.
	_, err := create(dev, org, rcv.URL)
	wantCode(t, "a developer adding a webhook", err, connect.CodePermissionDenied)
	_, err = webhooksClient(srv, dev).ListWebhooks(ctx, req(&customerv1.ListWebhooksRequest{OrganizationId: org}))
	wantCode(t, "a developer listing webhooks", err, connect.CodePermissionDenied)
	_, err = create(stranger, org, rcv.URL)
	wantCode(t, "another organization's owner adding a webhook", err, connect.CodeNotFound)
	for _, bad := range []string{"http://hooks.example.com/", "https://10.0.0.1/hook", "https://169.254.169.254/latest/meta-data/",
		"https://[fd00:ec2::254]/", "https://192.168.1.10/", "https://2130706433/", "https://hooks.example.com:8443/", "https://printer.local/"} {
		_, err = create(admin, org, bad)
		wantCode(t, "webhook to "+bad, err, connect.CodeInvalidArgument)
	}
	_, err = webhooksClient(srv, admin).CreateWebhook(ctx, req(&customerv1.CreateWebhookRequest{OrganizationId: org, Url: rcv.URL, EventTypes: []string{"webhook.test"}}))
	wantCode(t, "subscribing to test events only", err, connect.CodeInvalidArgument)

	// An admin adds one; the secret is shown once and stored sealed.
	res, err := create(admin, org, rcv.URL+"/patchpilot")
	if err != nil {
		t.Fatal(err)
	}
	secret, hook := res.Msg.GetData().GetSecret(), res.Msg.GetData().GetWebhook()
	if !strings.HasPrefix(secret, webhooks.SecretPrefix) || hook.GetSecretHint() != secret[:webhooks.SecretHintLen] || len(hook.GetEventTypes()) != 4 {
		t.Fatalf("created = %v with secret %q", hook, secret)
	}
	var logged string
	waitRow(t, "SELECT response_body FROM ops.request_logs WHERE request_id = $1", []any{res.Header().Get("X-Request-Id")}, &logged)
	if strings.Contains(logged, secret) {
		t.Fatal("the request log kept the webhook secret")
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM webhook_endpoints WHERE position(convert_to($1, 'UTF8') IN secret_sealed) > 0", secret[len(webhooks.SecretPrefix):]); n != 0 {
		t.Fatal("the secret is stored in clear")
	}
	list, err := webhooksClient(srv, owner).ListWebhooks(ctx, req(&customerv1.ListWebhooksRequest{OrganizationId: org}))
	if err != nil || len(list.Msg.GetData().GetWebhooks()) != 1 || !list.Msg.GetData().GetEnabled() || len(list.Msg.GetData().GetEventTypes()) != len(webhooks.Types) {
		t.Fatalf("list = %v %v", list, err)
	}
	if strings.Contains(list.Msg.String(), secret) {
		t.Fatal("the list shows the secret")
	}
	_, err = webhooksClient(srv, stranger).RotateWebhookSecret(ctx, req(&customerv1.RotateWebhookSecretRequest{OrganizationId: strangerOrg, WebhookId: hook.GetId()}))
	wantCode(t, "rotating another organization's webhook", err, connect.CodeNotFound)
	_, err = webhooksClient(srv, stranger).DeleteWebhook(ctx, req(&customerv1.DeleteWebhookRequest{OrganizationId: org, WebhookId: hook.GetId()}))
	wantCode(t, "deleting another organization's webhook", err, connect.CodeNotFound)

	// A deployment state change is delivered, signed, with the deployment described.
	s := shipApp(t, srv, owner, org, newTrust(t), 1)
	dep := createDeployment(t, srv, s, s.update, "staging", 10000)
	depID := dep["id"].(string)
	rollout(t, srv, s, depID, 10000)
	if _, err := deploymentClient(srv, owner).PauseDeployment(ctx, req(&customerv1.PauseDeploymentRequest{OrganizationId: org, AppId: s.app, DeploymentId: depID})); err != nil {
		t.Fatal(err)
	}
	if n := dispatch(t, rcv); n != 2 {
		t.Fatalf("dispatched %d deliveries, want published and paused", n)
	}
	byType := map[string]received{}
	for _, r := range rcv.take() {
		if err := webhooks.Verify(secret, r.header.Get(webhooks.SignatureHeader), r.body, time.Now(), 5*time.Minute); err != nil {
			t.Fatalf("%s: signature: %v", r.event.Type, err)
		}
		byType[r.event.Type] = r
	}
	paused := byType[webhooks.DeploymentPaused]
	d, _ := paused.event.Data["deployment"].(map[string]any)
	if _, ok := byType[webhooks.DeploymentPublished]; !ok || paused.event.OrganizationID != org || d["id"] != depID || d["state"] != "paused" ||
		paused.header.Get("PatchPilot-Event-Id") != paused.event.ID || paused.header.Get("User-Agent") != "PatchPilot-Webhooks/1" {
		t.Fatalf("received %v; paused = %+v", byType, paused.event)
	}
	deliveries := func() []*customerv1.WebhookDelivery {
		t.Helper()
		res, err := webhooksClient(srv, admin).ListWebhookDeliveries(ctx, req(&customerv1.ListWebhookDeliveriesRequest{OrganizationId: org, WebhookId: hook.GetId()}))
		if err != nil {
			t.Fatal(err)
		}
		return res.Msg.GetData().GetDeliveries()
	}
	for _, d := range deliveries() {
		if d.GetState() != "succeeded" || d.GetStatusCode() != 200 || d.GetAttempts() != 1 || d.GetResponseSnippet() != `{"ok":true}` || d.GetNextAttemptTime() != nil {
			t.Fatalf("delivery log row = %v", d)
		}
	}

	// A guardrail pause, as the worker writes it, becomes guardrail.paused.
	if err := execInTenant(pool(t, workerURL), uuid.MustParse(org), `INSERT INTO audit_events (org_id, action, outcome, request_id, actor_type, target_type, target_id)
		VALUES ($1, 'deployment.auto_pause', 'success', 'test', 'system', 'deployment', $2)`, org, depID); err != nil {
		t.Fatal(err)
	}
	dispatch(t, rcv)
	if got := rcv.take(); len(got) != 1 || got[0].event.Type != webhooks.GuardrailPaused || got[0].event.Data["actor"] != "system" {
		t.Fatalf("guardrail events = %+v", got)
	}

	// A failing endpoint is retried with backoff and given up on after 8 attempts.
	rcv.answer(http.StatusInternalServerError)
	if _, err := webhooksClient(srv, admin).SendTestWebhook(ctx, req(&customerv1.SendTestWebhookRequest{OrganizationId: org, WebhookId: hook.GetId()})); err != nil {
		t.Fatal(err)
	}
	dispatch(t, rcv)
	first := deliveries()[0]
	if first.GetState() != "pending" || first.GetAttempts() != 1 || first.GetStatusCode() != 500 || !strings.Contains(first.GetError(), "500") ||
		first.GetNextAttemptTime().AsTime().Before(time.Now().Add(50*time.Second)) {
		t.Fatalf("after one failure = %v, want pending with a retry about a minute later", first)
	}
	for range 10 {
		if err := execInTenant(pool(t, ownerURL), uuid.MustParse(org), "UPDATE webhook_deliveries SET next_attempt_at = now() WHERE state = 'pending'"); err != nil {
			t.Fatal(err)
		}
		dispatch(t, rcv)
	}
	failed := deliveries()[0]
	tries := rcv.take()
	if failed.GetState() != "failed" || failed.GetAttempts() != worker.MaxWebhookAttempts || len(tries) != worker.MaxWebhookAttempts || failed.GetNextAttemptTime() != nil {
		t.Fatalf("after retries = %v and %d requests, want failed after %d", failed, len(tries), worker.MaxWebhookAttempts)
	}
	if tries[0].event.Type != webhooks.Test || tries[0].event.ID != tries[7].event.ID {
		t.Fatalf("retries carried %s then %s, want the same test event", tries[0].event.ID, tries[7].event.ID)
	}

	// Redelivery sends the same event again as a new delivery.
	rcv.answer(http.StatusOK)
	if _, err := webhooksClient(srv, owner).RedeliverWebhook(ctx, req(&customerv1.RedeliverWebhookRequest{OrganizationId: org, DeliveryId: failed.GetId()})); err != nil {
		t.Fatal(err)
	}
	_, err = webhooksClient(srv, stranger).RedeliverWebhook(ctx, req(&customerv1.RedeliverWebhookRequest{OrganizationId: strangerOrg, DeliveryId: failed.GetId()}))
	wantCode(t, "redelivering another organization's delivery", err, connect.CodeNotFound)
	dispatch(t, rcv)
	if got := rcv.take(); len(got) != 1 || got[0].event.ID != tries[0].event.ID || deliveries()[0].GetState() != "succeeded" {
		t.Fatalf("redelivery = %+v", got)
	}

	// Rotation: the next request is signed with the new secret only.
	rot, err := webhooksClient(srv, owner).RotateWebhookSecret(ctx, req(&customerv1.RotateWebhookSecretRequest{OrganizationId: org, WebhookId: hook.GetId()}))
	if err != nil {
		t.Fatal(err)
	}
	newSecret := rot.Msg.GetData().GetSecret()
	if newSecret == secret || rot.Msg.GetData().GetWebhook().GetRotateTime() == nil {
		t.Fatalf("rotate = %v", rot.Msg.GetData().GetWebhook())
	}
	if _, err := webhooksClient(srv, owner).SendTestWebhook(ctx, req(&customerv1.SendTestWebhookRequest{OrganizationId: org, WebhookId: hook.GetId()})); err != nil {
		t.Fatal(err)
	}
	dispatch(t, rcv)
	got := rcv.take()
	if len(got) != 1 {
		t.Fatalf("test event after rotation: %d requests", len(got))
	}
	sig := got[0].header.Get(webhooks.SignatureHeader)
	if webhooks.Verify(newSecret, sig, got[0].body, time.Now(), 5*time.Minute) != nil || webhooks.Verify(secret, sig, got[0].body, time.Now(), 5*time.Minute) == nil {
		t.Fatal("after rotation the request must verify with the new secret and not the old one")
	}

	// Quota thresholds: 80% and 100% of the Free plan's 500 activations, each once.
	if err := execInTenant(pool(t, workerURL), uuid.MustParse(org), "UPDATE subscriptions SET status = 'canceled' WHERE org_id = $1", org); err != nil {
		t.Fatal(err)
	}
	ledger := func(from, to int) {
		t.Helper()
		if err := execInTenant(pool(t, ownerURL), uuid.MustParse(org), `INSERT INTO usage_ledger (org_id, app_id, installation_id, update_id, month)
			SELECT $1, $2, 'quota-' || lpad(g::text, 5, '0'), $3, date_trunc('month', now() AT TIME ZONE 'UTC')::date FROM generate_series($4::int, $5::int) g`,
			org, s.app, s.update, from, to); err != nil {
			t.Fatal(err)
		}
		recorded(t, dl, eventBatch(s, "quota-check-"+uuid.NewString()[:8], ev("session_start", s.update, time.Now(), "")), 1)
		rollup(t)
		dispatch(t, rcv)
	}
	ledger(1, 399)
	if got := rcv.take(); len(got) != 0 {
		t.Fatalf("at 79%%: %d quota events", len(got))
	}
	ledger(400, 400)
	ledger(401, 401)
	got = rcv.take()
	if len(got) != 1 || got[0].event.Type != webhooks.QuotaThreshold || got[0].event.Data["percent"] != float64(80) || got[0].event.Data["limit"] != float64(500) {
		t.Fatalf("at 80%% = %+v, want one quota.threshold at 80", got)
	}
	ledger(402, 500)
	if got := rcv.take(); len(got) != 1 || got[0].event.Data["percent"] != float64(100) || got[0].event.Data["used"] != float64(500) {
		t.Fatalf("at 100%% = %+v, want one quota.threshold at 100", got)
	}

	// Deleting the endpoint removes its log; later changes queue nothing.
	if _, err := webhooksClient(srv, admin).DeleteWebhook(ctx, req(&customerv1.DeleteWebhookRequest{OrganizationId: org, WebhookId: hook.GetId()})); err != nil {
		t.Fatal(err)
	}
	if _, err := deploymentClient(srv, owner).ResumeDeployment(ctx, req(&customerv1.ResumeDeploymentRequest{OrganizationId: org, AppId: s.app, DeploymentId: depID})); err != nil {
		t.Fatal(err)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM webhook_deliveries WHERE org_id = $1", org); n != 0 {
		t.Fatalf("%d deliveries left after delete", n)
	}

	for action, want := range map[string]int{"webhook.create": 1, "webhook.rotate": 1, "webhook.test": 2, "webhook.redeliver": 1, "webhook.delete": 1} {
		if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = $1 AND outcome = 'success'", action); n != want {
			t.Errorf("%s audited %d times, want %d", action, n, want)
		}
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action IN ('webhook.create', 'webhook.list') AND outcome = 'denied'"); n != 2 {
		t.Errorf("developer refusals audited %d times, want 2", n)
	}
}
