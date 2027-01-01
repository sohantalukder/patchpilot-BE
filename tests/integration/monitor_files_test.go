//go:build integration

package integration

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// TestAttachedFiles covers S6 slice b on the server (ADR-0051 §3): files an
// error names get slots without any capture option, uploads are checked
// against their declared type, too many or a wrong type make the record
// invalid, and the console reads a file only with a sensitive read.
func TestAttachedFiles(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServer(t)
	owner, viewer := newCustomer(t, "owner"), newCustomer(t, "viewer")
	org := newOrgFor(t, orgClient(srv, owner), "Files").GetId()
	app := newApp(t, srv, owner, org, slugFor("fl")).GetId()
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	if _, err := monitoringClient(srv, owner).SetMonitoring(ctx, req(&customerv1.SetMonitoringRequest{OrganizationId: org, AppId: app, Monitoring: "on"})); err != nil {
		t.Fatal(err)
	}
	installation := "install-" + uuid.NewString()[:8]
	_, ans, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	tok := ans["token"].(string)
	logID, jsonID, badID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	withFiles := func(files ...map[string]any) map[string]any {
		fs := make([]any, len(files))
		for i, f := range files {
			fs[i] = f
		}
		return monitorRecord(t, "error", map[string]any{"handled": true, "mechanism": "captured", "attachments": fs,
			"exceptions": []any{map[string]any{"type": "SyncError", "language": "dart", "frames": []any{}}}})
	}
	file := func(id, name, typ string, size int) map[string]any {
		return map[string]any{"id": id, "name": name, "contentType": typ, "size": size}
	}
	c, a, _ := postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, tok, newV7(t),
		withFiles(file(logID, "sync.log", "text/plain", 15), file(jsonID, "cart.json", "application/json", 7), file(badID, "state.json", "application/json", 5)),
		withFiles(file(uuid.NewString(), "a.zip", "application/zip", 5)),
		withFiles(file(uuid.NewString(), "1", "text/plain", 1), file(uuid.NewString(), "2", "text/plain", 1), file(uuid.NewString(), "3", "text/plain", 1), file(uuid.NewString(), "4", "text/plain", 1))))
	if c != 202 || a["accepted"] != float64(1) || a["invalid"] != float64(2) {
		t.Fatalf("records = %d %v, want a zip and four files invalid", c, a)
	}
	for id, body := range map[string]string{logID: "sync failed at 3", jsonID: `{"a":1}`, badID: `{"a":`} {
		if code := uploadAttachment(t, in, id, tok, "application/vnd.patchpilot.file", []byte(body)); code != 202 {
			t.Fatalf("upload %s = %d", id, code)
		}
	}
	if code := uploadAttachment(t, in, uuid.NewString(), tok, "application/vnd.patchpilot.file", []byte("x")); code != 404 {
		t.Fatalf("upload without a slot = %d, want 404", code)
	}
	drain(t)
	storeScreenshots(t)

	number := int32(countInOrg(t, org, "SELECT number FROM app_issues WHERE app_id = $1 AND type = 'SyncError'", app))
	events := func(p person, sensitive bool) *customerv1.IssueEvent {
		t.Helper()
		r, err := monitoringClient(srv, p).ListIssueEvents(ctx, req(&customerv1.ListIssueEventsRequest{OrganizationId: org, AppId: app, Number: number, IncludeSensitive: sensitive}))
		if err != nil || len(r.Msg.GetData().GetEvents()) != 1 {
			t.Fatalf("events = %v, %v", r, err)
		}
		return r.Msg.GetData().GetEvents()[0]
	}
	states := map[string]string{}
	for _, f := range events(owner, true).GetFiles() {
		states[f.GetName()] = f.GetState()
	}
	if states["sync.log"] != "ready" || states["cart.json"] != "ready" || states["state.json"] != "rejected" {
		t.Fatalf("file states = %v", states)
	}
	if len(events(viewer, false).GetFiles()) != 0 {
		t.Fatal("files without a sensitive read")
	}
	got, err := monitoringClient(srv, owner).GetAttachedFile(ctx, req(&customerv1.GetAttachedFileRequest{OrganizationId: org, AppId: app, Id: logID}))
	if err != nil || got.Msg.GetData().GetName() != "sync.log" || got.Msg.GetData().GetContentType() != "text/plain" || string(got.Msg.GetData().GetData()) != "sync failed at 3" {
		t.Fatalf("file = %v, %v", got, err)
	}
	_, err = monitoringClient(srv, viewer).GetAttachedFile(ctx, req(&customerv1.GetAttachedFileRequest{OrganizationId: org, AppId: app, Id: logID}))
	wantCode(t, "a viewer reading a file", err, connect.CodePermissionDenied)
	_, err = monitoringClient(srv, owner).GetAttachedFile(ctx, req(&customerv1.GetAttachedFileRequest{OrganizationId: org, AppId: app, Id: badID}))
	wantCode(t, "reading a rejected file", err, connect.CodeNotFound)
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'monitoring.sensitive_read' AND outcome = 'success'"); n < 2 {
		t.Fatalf("%d audited sensitive reads", n)
	}
}
