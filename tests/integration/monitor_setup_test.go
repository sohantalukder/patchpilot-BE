//go:build integration

package integration

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
)

func monitoringClient(srv *httptest.Server, p person) customerv1connect.MonitoringClient {
	return customerv1connect.NewMonitoringClient(srv.Client(), srv.URL, connect.WithProtoJSON(),
		connect.WithInterceptors(withHeaders(customerOrigin, customerAccount.cookie+"="+p.Token)))
}

// TestMonitoringSetup covers the Setup screen's calls (ADR-0036, P14 A1):
// who may read and change an app's monitoring, and each checklist step
// turning on from what ingest-api stores.
func TestMonitoringSetup(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServer(t)
	owner, dev, billing, stranger := newCustomer(t, "owner"), newCustomer(t, "dev"), newCustomer(t, "billing"), newCustomer(t, "stranger")
	org := newOrgFor(t, orgClient(srv, owner), "Setup").GetId()
	app := newApp(t, srv, owner, org, slugFor("setup")).GetId()
	join(t, srv, owner, org, dev, customerv1.Role_ROLE_DEVELOPER)
	join(t, srv, owner, org, billing, customerv1.Role_ROLE_BILLING)

	get := func(p person, appID string) (*customerv1.MonitoringSetup, error) {
		r, err := monitoringClient(srv, p).GetMonitoringSetup(ctx, req(&customerv1.GetMonitoringSetupRequest{OrganizationId: org, AppId: appID}))
		if err != nil {
			return nil, err
		}
		return r.Msg.GetData(), nil
	}
	set := func(p person, state string) (*customerv1.MonitoringSetup, error) {
		r, err := monitoringClient(srv, p).SetMonitoring(ctx, req(&customerv1.SetMonitoringRequest{OrganizationId: org, AppId: app, Monitoring: state}))
		if err != nil {
			return nil, err
		}
		return r.Msg.GetData(), nil
	}

	s, err := get(dev, app)
	if err != nil || s.GetMonitoring() != "paused" || s.GetUpdateTime() != nil || s.GetSdkSeenTime() != nil || s.GetFirstRecordDay() != "" || s.GetTestErrorTime() != nil {
		t.Fatalf("new app setup = %v, %v", s, err)
	}
	_, err = get(billing, app)
	wantCode(t, "billing reading monitoring", err, connect.CodePermissionDenied)
	_, err = get(stranger, app)
	wantCode(t, "a stranger reading monitoring", err, connect.CodeNotFound)
	_, err = get(dev, uuid.NewString())
	wantCode(t, "an unknown app", err, connect.CodeNotFound)
	_, err = set(dev, "on")
	wantCode(t, "a developer turning monitoring on", err, connect.CodePermissionDenied)
	_, err = set(owner, "loud")
	wantCode(t, "an unknown state", err, connect.CodeInvalidArgument)

	// The SDK asking before monitoring was ever turned on leaves no mark.
	installation := "install-" + uuid.NewString()[:8]
	postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	if s, err = set(owner, "on"); err != nil || s.GetMonitoring() != "on" || s.GetUpdateTime() == nil || s.GetSdkSeenTime() != nil {
		t.Fatalf("turned on = %v, %v", s, err)
	}

	_, ans, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	token, _ := ans["token"].(string)
	s, _ = get(dev, app)
	seen := s.GetSdkSeenTime().AsTime()
	if s.GetSdkSeenTime() == nil || time.Since(seen) > time.Minute {
		t.Fatalf("after a config call = %v", s)
	}
	postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", token))
	if s, _ = get(dev, app); !s.GetSdkSeenTime().AsTime().Equal(seen) {
		t.Fatalf("a second config call within the hour moved sdk_seen_time: %v -> %v", seen, s.GetSdkSeenTime().AsTime())
	}

	// An ordinary error stores a record; only the test error's fingerprint marks the test step.
	session := newV7(t)
	plain := monitorRecord(t, "error", map[string]any{"handled": true, "mechanism": "captured",
		"exceptions": []any{map[string]any{"type": "StateError", "language": "dart"}}})
	_, ans, _ = postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, token, session, plain))
	wantCounts(t, ans, 1, 0, 0, 0, "on")
	s, _ = get(dev, app)
	if s.GetFirstRecordDay() != time.Now().UTC().Format(time.DateOnly) || s.GetTestErrorTime() != nil {
		t.Fatalf("after an ordinary error = %v", s)
	}
	test := monitorRecord(t, "error", map[string]any{"handled": true, "mechanism": "captured", "fingerprint": []any{"patchpilot-test-error"},
		"exceptions": []any{map[string]any{"type": "PatchPilotTestError", "message": "test", "language": "javascript"}}})
	_, ans, _ = postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, token, session, test))
	wantCounts(t, ans, 1, 0, 0, 0, "on")
	if s, _ = get(dev, app); s.GetTestErrorTime() == nil {
		t.Fatalf("after a test error = %v", s)
	}

	// Pausing stops ingest; the steps already done stay done.
	if s, err = set(owner, "paused"); err != nil || s.GetMonitoring() != "paused" || s.GetTestErrorTime() == nil {
		t.Fatalf("paused = %v, %v", s, err)
	}
	_, ans, _ = postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, token, session, monitorRecord(t, "log", map[string]any{"severity": "info", "body": "hi"})))
	wantCounts(t, ans, 0, 0, 0, 1, "paused")

	if got := auditOutcomes(t, uuid.MustParse(org), "monitoring.set_on") + "/" + auditOutcomes(t, uuid.MustParse(org), "monitoring.set_paused") + "/" + auditOutcomes(t, uuid.MustParse(org), "monitoring.set"); got != "success/success/denied" {
		t.Fatalf("audit outcomes = %s", got)
	}
}
