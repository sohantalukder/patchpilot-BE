//go:build integration

package integration

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	adminv1 "github.com/sohantalukder/patchpilot/internal/gen/admin/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/admin/v1/adminv1connect"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

func incidentsClient(srv *httptest.Server, p person) adminv1connect.IncidentsClient {
	return adminv1connect.NewIncidentsClient(srv.Client(), srv.URL, connect.WithProtoJSON(),
		connect.WithInterceptors(withHeaders(staffOrigin, staffAccount.cookie+"="+p.Token)))
}

// TestIncidentHoldsPauseUntilSecurityReleases checks ADR-0021: only security
// and operations hold; a hold pauses delivery to new installations and the
// customer can't resume but can still withdraw; only security releases, and
// release leaves the deployment paused; both audit logs record it; admin-api
// still can't write deployments directly.
func TestIncidentHoldsPauseUntilSecurityReleases(t *testing.T) {
	ctx := context.Background()
	srv, dl, staff := customerServer(t), deliveryServer(t), staffServer(t, "mfa")
	startWorker(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Held").GetId()
	s := shipApp(t, srv, owner, org, newTrust(t), 1)
	dep := fmt.Sprint(createDeployment(t, srv, s, s.update, "staging", 10000)["id"])
	if st := rollout(t, srv, s, dep, 10000); st["status"] != "published" {
		t.Fatalf("rollout = %v", st)
	}

	bill, olu, sec := newStaff(t, "bill"), newStaff(t, "ops-olu"), newStaff(t, "sec-sia")
	for p, role := range map[*person]string{&bill: "billing", &olu: "operations", &sec: "security"} {
		if _, err := pool(t, ownerURL).Exec(ctx, "INSERT INTO staff.role_assignments (identity_id, role) VALUES ($1, $2)", p.ID, role); err != nil {
			t.Fatal(err)
		}
	}
	hold := func(p person, reason string) (string, error) {
		res, err := incidentsClient(staff, p).HoldDeployment(ctx, req(&adminv1.HoldDeploymentRequest{OrganizationId: org, DeploymentId: dep, Reason: reason}))
		if err != nil {
			return "", err
		}
		return res.Msg.GetData().GetHoldId(), nil
	}
	release := func(p person, id string) error {
		_, err := incidentsClient(staff, p).ReleaseHold(ctx, req(&adminv1.ReleaseHoldRequest{HoldId: id, Note: "Customer fixed the crash in update 2"}))
		return err
	}

	_, err := hold(bill, "Crash reports spiking after this update")
	wantCode(t, "billing holding", err, connect.CodePermissionDenied)
	_, err = hold(olu, "crash")
	wantCode(t, "short reason", err, connect.CodeInvalidArgument)
	holdID, err := hold(olu, "Crash reports spiking after this update")
	if err != nil {
		t.Fatalf("operations holding: %v", err)
	}
	_, err = hold(sec, "Holding it a second time")
	wantCode(t, "holding a paused deployment", err, connect.CodeNotFound)

	if _, a, _ := check(t, dl, checkBody(s, "staging", "install-new-after-hold", 0)); a["status"] != "no_update" {
		t.Fatalf("delivery to a new installation during a hold = %v, want no_update", a["status"])
	}
	if code, b := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments/"+dep+"/resume", s.token, nil); code != 409 || !strings.Contains(fmt.Sprint(b["detail"]), "Crash reports spiking") {
		t.Fatalf("customer resuming a held deployment = %d %v", code, b)
	}
	got, err := deploymentClient(srv, owner).GetDeployment(ctx, req(&customerv1.GetDeploymentRequest{OrganizationId: org, AppId: s.app, DeploymentId: dep}))
	if err != nil || got.Msg.GetData().GetDeployment().GetHold().GetReason() != "Crash reports spiking after this update" || got.Msg.GetData().GetDeployment().GetHold().GetStaffName() == "" {
		t.Fatalf("customer's view of the hold = %v, %v", got, err)
	}

	wantCode(t, "operations releasing", release(olu, holdID), connect.CodePermissionDenied)
	if err := release(sec, holdID); err != nil {
		t.Fatalf("security releasing: %v", err)
	}
	wantCode(t, "releasing twice", release(sec, holdID), connect.CodeNotFound)
	if code, b := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments/"+dep+"/resume", s.token, nil); code != 200 {
		t.Fatalf("customer resuming after release = %d %v", code, b)
	}

	// A hold never stops the customer making things safer.
	if _, err := hold(sec, "Second incident on the same update"); err != nil {
		t.Fatal(err)
	}
	step, payload := prepare(t, srv, s, dep, map[string]any{"action": "withdraw"})
	if code, b := publish(t, srv, s, dep, step, payload, s.keys.deploy); code != 200 || b["action"] != "withdraw" {
		t.Fatalf("customer withdrawing a held deployment = %d %v", code, b)
	}

	if _, err := pool(t, adminURL).Exec(ctx, "UPDATE deployments SET state = 'active' WHERE id = $1", dep); sqlState(err) != insufficientPrivilege {
		t.Fatalf("admin role updating deployments: %v, want permission denied", err)
	}
	actions := auditActions(t, uuid.MustParse(org), uuid.MustParse(dep))
	if strings.Count(actions, "deployment.hold") != 2 || strings.Count(actions, "deployment.release") != 1 {
		t.Errorf("organization audit %q, want 2 holds and 1 release", actions)
	}
	for action, want := range map[string]int{"incident.hold": 2, "incident.release": 1} {
		var n int
		if err := pool(t, ownerURL).QueryRow(ctx, "SELECT count(*) FROM staff.audit_events WHERE action = $1 AND outcome = 'success'", action).Scan(&n); err != nil || n < want {
			t.Errorf("staff audit %s = %d %v, want at least %d", action, n, err, want)
		}
	}
	list, err := incidentsClient(staff, olu).ListHolds(ctx, req(&adminv1.ListHoldsRequest{}))
	if err != nil || len(list.Msg.GetData().GetHolds()) < 2 {
		t.Fatalf("operations listing holds = %v, %v", list, err)
	}
}
