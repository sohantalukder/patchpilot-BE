//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// dataBatch is a data SDK batch: no runtime, the store build's version.
func dataBatch(s *shipped, installation string, events ...map[string]any) map[string]any {
	b := eventBatch(s, installation, events...)
	delete(b, "runtimeId")
	b["appVersion"] = "2.1.0"
	b["osVersion"] = "15"
	b["sdkVersion"] = "0.3.0"
	return b
}

// TestDataSDKSessionsReachInsights checks ADR-0039: a batch without a runtime is
// stored when it holds only session_start events for one of the app's
// platforms, it reaches reach and the dimensions (with app_version) but not
// the runtimes rollup, and anything else without a runtime is refused or
// stores nothing.
func TestDataSDKSessionsReachInsights(t *testing.T) {
	ctx := context.Background()
	srv, dl := customerServer(t), deliveryServer(t)
	startWorker(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Data sessions").GetId()
	s := shipApp(t, srv, owner, org, newTrust(t), 1)
	now := time.Now().UTC()

	recorded(t, dl, dataBatch(s, "data-install-1", ev("session_start", "", now.Add(-time.Minute), "")), 1)
	if n := countInOrg(t, org, "SELECT count(*) FROM device_events WHERE installation_id = 'data-install-1' AND runtime_id IS NULL AND app_version = '2.1.0'"); n != 1 {
		t.Fatalf("%d data sessions stored, want 1", n)
	}

	for name, b := range map[string]map[string]any{
		"update event":         dataBatch(s, "data-install-2", ev("update_downloaded", s.update, now, "")),
		"session on an update": dataBatch(s, "data-install-2", ev("session_start", s.update, now, "")),
		"nil runtime": func() map[string]any {
			b := eventBatch(s, "data-install-2", ev("session_start", "", now, ""))
			b["runtimeId"] = uuid.Nil.String()
			return b
		}(),
		"bad app version": func() map[string]any {
			b := dataBatch(s, "data-install-2", ev("session_start", "", now, ""))
			b["appVersion"] = "2 1"
			return b
		}(),
	} {
		if code, _ := postEvents(t, dl, b); code != 400 {
			t.Fatalf("%s: status %d, want 400", name, code)
		}
	}

	other := dataBatch(s, "data-install-3", ev("session_start", "", now, ""))
	other["appId"] = uuid.NewString()
	recorded(t, dl, other, 0)
	elsewhere := dataBatch(s, "data-install-3", ev("session_start", "", now, ""))
	elsewhere["organizationId"] = newOrgFor(t, orgClient(srv, owner), "Other tenant").GetId()
	recorded(t, dl, elsewhere, 0)

	rollup(t)
	in, err := analyticsClient(srv, owner).GetAppInsights(ctx, req(&customerv1.GetAppInsightsRequest{OrganizationId: org, AppId: s.app, Days: 7}))
	if err != nil {
		t.Fatal(err)
	}
	var version int32
	for _, p := range in.Msg.GetData().GetDimensions() {
		if p.GetDimension() == "app_version" && p.GetValue() == "2.1.0" {
			version += p.GetInstallations()
		}
	}
	if version != 1 {
		t.Fatalf("app_version 2.1.0 installations = %d, want 1", version)
	}
	if pts := in.Msg.GetData().GetRuntimePoints(); len(pts) != 0 {
		t.Fatalf("runtime points = %v, want none for a data session", pts)
	}
	var reach int32
	for _, p := range in.Msg.GetData().GetReach() {
		if p.GetDay() == day(now) {
			reach = p.GetActive_7D()
		}
	}
	if reach != 1 {
		t.Fatalf("active 7d today = %d, want 1", reach)
	}
}
