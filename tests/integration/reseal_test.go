//go:build integration

package integration

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/storerelease"
	"github.com/sohantalukder/patchpilot/internal/domain/webhooks"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/platform/sealing"
	"github.com/sohantalukder/patchpilot/internal/storeapi/storetest"
	"github.com/sohantalukder/patchpilot/internal/worker"
)

// TestSealingKeyRotation covers the P12 rotation drill in code: with the new
// key current and the old one previous, the worker re-seals webhook secrets
// and store credentials, which then open under the new key alone; a value no
// configured key opens fails the job, after re-sealing the rest. It reseals
// back afterwards, so later tests keep the usual test keys. Other tests seed
// webhook rows with made-up sealed bytes, so in this shared database every
// run also reports those as unreadable.
func TestSealingKeyRotation(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	owner := newCustomer(t, "rotation")
	org := newOrgFor(t, orgClient(srv, owner), "Rotation").GetId()
	rcv := newReceiver(t)
	hook, err := webhooksClient(srv, owner).CreateWebhook(ctx, req(&customerv1.CreateWebhookRequest{OrganizationId: org, Url: rcv.URL + "/r", EventTypes: []string{webhooks.DeploymentPublished}}))
	if err != nil {
		t.Fatal(err)
	}
	app, _ := storeApp(t, srv, owner, org, customerv1.Framework_FRAMEWORK_REACT_NATIVE)
	_, err = storeClient(srv, owner).ConnectStore(ctx, req(&customerv1.ConnectStoreRequest{OrganizationId: org, AppId: app.GetId(), Platform: customerv1.Platform_PLATFORM_ANDROID,
		Key: &customerv1.ConnectStoreRequest_Play{Play: &customerv1.PlayKey{ServiceAccountJson: storetest.ServiceAccountJSON(t)}}}))
	if err != nil {
		t.Fatal(err)
	}
	hookID := uuid.MustParse(hook.Msg.GetData().GetWebhook().GetId())

	const oldHooks, oldStore = "webhook-secrets-key-local-dev-only-0001", "store-credentials-key-local-dev-only-0001"
	const newHooks, newStore = "webhook-secrets-key-local-dev-only-0002", "store-credentials-key-local-dev-only-0002"
	must := func(s *sealing.Sealer, err error) *sealing.Sealer {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	workers, log := pool(t, workerURL), slog.New(slog.NewTextHandler(io.Discard, nil))
	reseal := func(hooks, keys *sealing.Sealer) error {
		t.Helper()
		err := worker.Reseal(ctx, workers, hooks, keys, log)
		if err != nil && !strings.Contains(err.Error(), "open under no configured key") {
			t.Fatalf("reseal: %v", err)
		}
		return err
	}
	sealed := func(table, col string, id uuid.UUID) []byte {
		t.Helper()
		var b []byte
		if err := workers.QueryRow(ctx, "SELECT "+col+" FROM "+table+" WHERE id = $1", id).Scan(&b); err != nil {
			t.Fatal(err)
		}
		return b
	}
	var connID uuid.UUID
	if err := workers.QueryRow(ctx, "SELECT id FROM store_connections WHERE app_id = $1 AND platform = 'android'", app.GetId()).Scan(&connID); err != nil {
		t.Fatal(err)
	}
	opens := func(s *sealing.Sealer, table, col string, id uuid.UUID) bool {
		_, err := s.Open(sealed(table, col, id), id)
		return err == nil
	}

	reseal(must(webhooks.NewSealer(newHooks, oldHooks)), must(storerelease.NewSealer(newStore, oldStore)))
	t.Cleanup(func() {
		reseal(must(webhooks.NewSealer(oldHooks, newHooks)), must(storerelease.NewSealer(oldStore, newStore)))
	})
	if !opens(must(webhooks.NewSealer(newHooks)), "webhook_endpoints", "secret_sealed", hookID) || opens(must(webhooks.NewSealer(oldHooks)), "webhook_endpoints", "secret_sealed", hookID) {
		t.Fatal("the webhook secret is not sealed under the new key only")
	}
	if !opens(must(storerelease.NewSealer(newStore)), "store_connections", "credential_sealed", connID) || opens(must(storerelease.NewSealer(oldStore)), "store_connections", "credential_sealed", connID) {
		t.Fatal("the store credential is not sealed under the new key only")
	}

	// Run again: nothing left to do, nothing changes.
	before := sealed("webhook_endpoints", "secret_sealed", hookID)
	reseal(must(webhooks.NewSealer(newHooks, oldHooks)), nil)
	if string(sealed("webhook_endpoints", "secret_sealed", hookID)) != string(before) {
		t.Fatal("a value already under the current key was rewritten")
	}

	// Keys that open nothing fail the job and change nothing.
	if reseal(must(webhooks.NewSealer("webhook-secrets-key-local-dev-only-0003", "webhook-secrets-key-local-dev-only-0004")), nil) == nil {
		t.Fatal("keys that open nothing passed")
	}
	if string(sealed("webhook_endpoints", "secret_sealed", hookID)) != string(before) {
		t.Fatal("a failed reseal changed a value")
	}

	// The worker may rewrite only the sealed columns.
	if _, err := workers.Exec(ctx, "UPDATE webhook_endpoints SET url = 'https://evil.example/' WHERE id = $1", hookID); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("worker changing a webhook URL: %v", err)
	}
	if _, err := workers.Exec(ctx, "UPDATE store_connections SET credential_hint = 'x' WHERE id = $1", connID); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("worker changing a credential hint: %v", err)
	}
}
