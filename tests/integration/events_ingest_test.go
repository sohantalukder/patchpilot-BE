//go:build integration

package integration

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestEventsAreStoredOnceAndMarkTheirDays covers ingest (ADR-0017 §2–§3): a
// retried batch stores nothing new, foreign and stale events are dropped,
// future times are clamped and each day that gained events is marked dirty.
func TestEventsAreStoredOnceAndMarkTheirDays(t *testing.T) {
	srv, dl := customerServer(t), deliveryServer(t)
	startWorker(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Events").GetId()
	s := shipApp(t, srv, owner, org, newTrust(t), 1)
	other := shipApp(t, srv, owner, org, newTrust(t), 1)

	now := time.Now()
	yesterday := now.Add(-24 * time.Hour)
	batch := eventBatch(s, "install-one",
		ev("session_start", "", yesterday, ""),
		ev("update_downloaded", s.update, now.Add(-time.Minute), ""),
		ev("update_started", s.update, now.Add(time.Hour), ""), // device clock ahead
	)
	recorded(t, dl, batch, 3)
	recorded(t, dl, batch, 0)
	if n := countInOrg(t, org, "SELECT count(*) FROM device_events WHERE app_id = $1", s.app); n != 3 {
		t.Fatalf("stored %d events, want 3 after a retry", n)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM device_events WHERE app_id = $1 AND occurred_at > now()", s.app); n != 0 {
		t.Fatalf("%d events stored in the future, want the device time clamped", n)
	}
	// Both days were marked dirty: a rollup recomputes each of them (a running worker may already have).
	rollup(t)
	if n := countInOrg(t, org, "SELECT count(*) FROM (SELECT day FROM telemetry_daily_installs WHERE app_id = $1 UNION SELECT day FROM telemetry_daily_funnel WHERE app_id = $1) d", s.app); n != 2 {
		t.Fatalf("rollups exist for %d days, want yesterday and today", n)
	}

	recorded(t, dl, eventBatch(s, "install-one",
		ev("update_healthy", other.update, now, ""),           // another app's update
		ev("update_healthy", uuid.NewString(), now, ""),       // unknown update
		ev("session_start", "", now.Add(-8*24*time.Hour), ""), // too old
		ev("update_healthy", s.update, now, ""),
	), 1)

	// A runtime that isn't this app's stores nothing and looks the same as success.
	foreign := eventBatch(s, "install-one", ev("session_start", "", now, ""))
	foreign["runtimeId"] = other.runtime
	recorded(t, dl, foreign, 0)
	ios := eventBatch(s, "install-one", ev("session_start", "", now, ""))
	ios["platform"] = "ios"
	recorded(t, dl, ios, 0)
	if n := countInOrg(t, org, "SELECT count(*) FROM device_events WHERE app_id = $1", s.app); n != 4 {
		t.Fatalf("stored %d events, want 4", n)
	}
}

// TestEventsFromAnotherTenantAreNotStored sends one organization's app with
// another organization's ID: the tenant context of the request finds no runtime.
func TestEventsFromAnotherTenantAreNotStored(t *testing.T) {
	srv, dl := customerServer(t), deliveryServer(t)
	startWorker(t)
	a, b := newCustomer(t, "tenant a"), newCustomer(t, "tenant b")
	orgA := newOrgFor(t, orgClient(srv, a), "Tenant A").GetId()
	orgB := newOrgFor(t, orgClient(srv, b), "Tenant B").GetId()
	s := shipApp(t, srv, a, orgA, newTrust(t), 1)

	body := eventBatch(s, "install-x", ev("session_start", "", time.Now(), ""))
	body["organizationId"] = orgB
	recorded(t, dl, body, 0)
	if n := countInOrg(t, orgA, "SELECT count(*) FROM device_events WHERE app_id = $1", s.app); n != 0 {
		t.Fatalf("tenant A has %d events from a batch naming tenant B", n)
	}
	if n := countInOrg(t, orgB, "SELECT count(*) FROM device_events"); n != 0 {
		t.Fatalf("tenant B has %d events", n)
	}
}

// TestMalformedEventBatchesAreRefused checks the strict decoder and limits.
func TestMalformedEventBatchesAreRefused(t *testing.T) {
	srv, dl := customerServer(t), deliveryServer(t)
	startWorker(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Malformed events").GetId()
	s := shipApp(t, srv, owner, org, newTrust(t), 1)
	now := time.Now()
	ok := func() map[string]any { return eventBatch(s, "install-bad", ev("session_start", "", now, "")) }

	many := make([]map[string]any, 101)
	for i := range many {
		many[i] = ev("session_start", "", now, "")
	}
	cases := map[string]map[string]any{
		"unknown field":           func() map[string]any { b := ok(); b["ip"] = "10.0.0.1"; return b }(),
		"protocol 2":              func() map[string]any { b := ok(); b["protocol"] = 2; return b }(),
		"bad platform":            func() map[string]any { b := ok(); b["platform"] = "web"; return b }(),
		"short installation":      func() map[string]any { b := ok(); b["installationId"] = "x"; return b }(),
		"no events":               eventBatch(s, "install-bad"),
		"101 events":              eventBatch(s, "install-bad", many...),
		"unknown type":            eventBatch(s, "install-bad", ev("purchase", s.update, now, "")),
		"failure without code":    eventBatch(s, "install-bad", ev("update_download_failed", s.update, now, "")),
		"code on a healthy event": eventBatch(s, "install-bad", ev("update_healthy", s.update, now, "unhealthy")),
		"update event, no update": eventBatch(s, "install-bad", ev("update_started", "", now, "")),
		"free text in error":      eventBatch(s, "install-bad", ev("update_rolled_back", s.update, now, "user said hi")),
		"unknown field in event":  eventBatch(s, "install-bad", func() map[string]any { e := ev("session_start", "", now, ""); e["model"] = "SM-A346E"; return e }()),
		"negative time":           eventBatch(s, "install-bad", func() map[string]any { e := ev("session_start", "", now, ""); e["time"] = -1; return e }()),
	}
	for name, body := range cases {
		if code, out := postEvents(t, dl, body); code != 400 {
			t.Errorf("%s: %d %v, want 400", name, code, out)
		}
	}
	big := []byte(`{"protocol":1,"pad":"` + strings.Repeat("a", 70<<10) + `"}`)
	if code, out := postRawEvents(t, dl, big); code != 413 {
		t.Errorf("70 KiB body: %d %v, want 413", code, out)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM device_events"); n != 0 {
		t.Fatalf("%d events stored from refused batches", n)
	}
}

// TestEventBatchesAreRateLimitedPerInstallation sends 11 batches in a row.
func TestEventBatchesAreRateLimitedPerInstallation(t *testing.T) {
	srv, dl := customerServer(t), deliveryServer(t)
	startWorker(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Limited events").GetId()
	s := shipApp(t, srv, owner, org, newTrust(t), 1)
	for i := range 10 {
		if code, out := postEvents(t, dl, eventBatch(s, "install-busy", ev("session_start", "", time.Now(), ""))); code != 202 {
			t.Fatalf("batch %d = %d %v", i+1, code, out)
		}
	}
	code, out := postEvents(t, dl, eventBatch(s, "install-busy", ev("session_start", "", time.Now(), "")))
	if code != 429 {
		t.Fatalf("11th batch = %d %v, want 429", code, out)
	}
	recorded(t, dl, eventBatch(s, "install-calm", ev("session_start", "", time.Now(), "")), 1)
}

// TestDeliveryRoleCannotReadEvents keeps the public API write-only on telemetry.
func TestDeliveryRoleCannotReadEvents(t *testing.T) {
	p := pool(t, deliveryURL)
	org := uuid.New()
	for _, q := range []string{
		"SELECT installation_id FROM device_events",
		"SELECT count(*) FROM telemetry_daily_installs",
		"DELETE FROM device_events",
		"UPDATE telemetry_dirty_days SET marked_at = now()",
	} {
		if err := execInTenant(p, org, q); sqlState(err) != "42501" {
			t.Errorf("%q as pp_delivery_api: %v, want permission denied", q, err)
		}
	}
}
