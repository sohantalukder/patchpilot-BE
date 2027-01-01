//go:build integration

package integration

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/worker"
)

// TestUserFeedback covers S11 on the server (ADR-0057): feedback records
// checked and stored, linked to the issue of the error they are about,
// contact details only with a sensitive read, status changes by triagers,
// and deletion with the installation's data.
func TestUserFeedback(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServer(t)
	owner, viewer := newCustomer(t, "owner"), newCustomer(t, "viewer")
	org := newOrgFor(t, orgClient(srv, owner), "Feedback").GetId()
	app := newApp(t, srv, owner, org, slugFor("fb")).GetId()
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	mon := monitoringClient(srv, owner)
	if _, err := mon.SetMonitoring(ctx, req(&customerv1.SetMonitoringRequest{OrganizationId: org, AppId: app, Monitoring: "on"})); err != nil {
		t.Fatal(err)
	}
	installation := "install-" + uuid.NewString()[:8]
	_, ans, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	tok := ans["token"].(string)

	crash := monitorRecord(t, "error", map[string]any{"handled": false, "mechanism": "dartFlutter",
		"exceptions": []any{map[string]any{"type": "CheckoutError", "language": "dart", "frames": []any{}}}})
	about := map[string]any{"message": "The pay button did nothing, then the app closed. Card 4111 1111 1111 1111", "name": "Dana",
		"email": "dana@example.com", "error": crash["id"]}
	general := map[string]any{"message": "Search is slow on my old phone."}
	c, a, _ := postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, tok, newV7(t), crash,
		monitorRecord(t, "feedback", about), monitorRecord(t, "feedback", general),
		monitorRecord(t, "feedback", map[string]any{"message": "   "}),
		monitorRecord(t, "feedback", map[string]any{"message": "x", "email": "not an email"})))
	if c != 202 || a["accepted"] != float64(3) || a["invalid"] != float64(2) {
		t.Fatalf("records = %d %v, want a blank message and a bad email invalid", c, a)
	}
	drain(t)
	number := int32(countInOrg(t, org, "SELECT number FROM app_issues WHERE app_id = $1 AND type = 'CheckoutError'", app))

	list := func(p person, status string, issue int32, contact bool) ([]*customerv1.UserFeedback, error) {
		r, err := monitoringClient(srv, p).ListFeedback(ctx, req(&customerv1.ListFeedbackRequest{OrganizationId: org, AppId: app, Status: status,
			IssueNumber: issue, IncludeContact: contact}))
		if err != nil {
			return nil, err
		}
		return r.Msg.GetData().GetFeedback(), nil
	}
	all, err := list(viewer, "", 0, false)
	if err != nil || len(all) != 2 {
		t.Fatalf("feedback = %v, %v", all, err)
	}
	var linked *customerv1.UserFeedback
	for _, f := range all {
		if f.GetIssueNumber() == number {
			linked = f
		}
		if f.GetName() != "" || f.GetEmail() != "" {
			t.Fatal("contact details without a sensitive read")
		}
	}
	if linked == nil || linked.GetIssueType() != "CheckoutError" || linked.GetAppVersion() != "4.2.0" || linked.GetMessage() != "The pay button did nothing, then the app closed. Card [card]" {
		t.Fatalf("the linked feedback = %v", linked)
	}
	_, err = list(viewer, "", 0, true)
	wantCode(t, "a viewer asking for contact details", err, connect.CodePermissionDenied)
	withContact, err := list(owner, "", number, true)
	if err != nil || len(withContact) != 1 || withContact[0].GetName() != "Dana" || withContact[0].GetEmail() != "dana@example.com" {
		t.Fatalf("the issue's feedback = %v, %v", withContact, err)
	}

	set := func(p person, id, status string) error {
		_, err := monitoringClient(srv, p).SetFeedbackStatus(ctx, req(&customerv1.SetFeedbackStatusRequest{OrganizationId: org, AppId: app, Id: id, Status: status}))
		return err
	}
	wantCode(t, "a viewer resolving feedback", set(viewer, linked.GetId(), "resolved"), connect.CodePermissionDenied)
	wantCode(t, "a status that doesn't exist", set(owner, linked.GetId(), "archived"), connect.CodeInvalidArgument)
	if err := set(owner, linked.GetId(), "resolved"); err != nil {
		t.Fatal(err)
	}
	if open, _ := list(owner, "open", 0, false); len(open) != 1 {
		t.Fatalf("open feedback = %v", open)
	}
	if done, _ := list(owner, "resolved", 0, false); len(done) != 1 || done[0].GetResolveTime() == nil {
		t.Fatalf("resolved feedback = %v", done)
	}

	// Deleting the installation's data deletes its feedback.
	if code, _, _ := postMonitor(t, in, "/v1/monitor/delete", monitorConfig(org, app, installation, "4.2.0", tok)); code != 202 {
		t.Fatalf("delete = %d", code)
	}
	if _, err := worker.DeleteInstallations(ctx, pool(t, workerURL)); err != nil {
		t.Fatal(err)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM app_feedback WHERE app_id = $1", app); n != 0 {
		t.Fatalf("%d feedback rows after the installation's data was deleted", n)
	}
}
