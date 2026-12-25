//go:build integration

package integration

import (
	"context"
	"fmt"
	"testing"
	"time"

	"connectrpc.com/connect"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// TestGuardrailPausesOnlyWhenTheCustomerAskedForIt checks the P7 gate's
// "control guardrails can safely stop expansion": a bad rollback rate does
// nothing without a guardrail, a guardrail below its sample does nothing,
// and once it trips the worker pauses (never rolls back) and audits it.
func TestGuardrailPausesOnlyWhenTheCustomerAskedForIt(t *testing.T) {
	ctx := context.Background()
	srv, dl := customerServer(t), deliveryServer(t)
	startWorker(t)
	owner, developer := newCustomer(t, "owner"), newCustomer(t, "developer")
	org := newOrgFor(t, orgClient(srv, owner), "Guardrails").GetId()
	join(t, srv, owner, org, developer, customerv1.Role_ROLE_DEVELOPER)
	s := shipApp(t, srv, owner, org, newTrust(t), 1)
	dep := createDeployment(t, srv, s, s.update, "staging", 10000)
	id := dep["id"].(string)
	rollout(t, srv, s, id, 10000)

	report := func(from, to int, rolledBack bool) {
		t.Helper()
		for i := from; i < to; i++ {
			events := []map[string]any{ev("update_started", s.update, time.Now(), "")}
			if rolledBack {
				events = append(events, ev("update_rolled_back", s.update, time.Now(), "unhealthy"))
			}
			recorded(t, dl, eventBatch(s, fmt.Sprintf("install-%04d", i), events...), len(events))
		}
	}
	state := func() customerv1.DeploymentState {
		t.Helper()
		res, err := deploymentClient(srv, owner).GetDeployment(ctx, req(&customerv1.GetDeploymentRequest{OrganizationId: org, AppId: s.app, DeploymentId: id}))
		if err != nil {
			t.Fatal(err)
		}
		return res.Msg.GetData().GetDeployment().GetState()
	}
	set := func(p person, maxBP, minStarts int32) (*connect.Response[customerv1.SetDeploymentGuardrailResponse], error) {
		return deploymentClient(srv, p).SetDeploymentGuardrail(ctx, req(&customerv1.SetDeploymentGuardrailRequest{
			OrganizationId: org, AppId: s.app, DeploymentId: id, Guardrail: &customerv1.Guardrail{MaxRollbackBasisPoints: maxBP, MinStarts: minStarts}}))
	}

	// Half of 60 installations roll back: without a guardrail nothing changes.
	report(0, 30, true)
	report(30, 60, false)
	rollup(t)
	if st := state(); st != customerv1.DeploymentState_DEPLOYMENT_STATE_ACTIVE {
		t.Fatalf("state without a guardrail = %v, want active", st)
	}

	_, err := set(developer, 1000, 100)
	wantCode(t, "developer setting a guardrail", err, connect.CodePermissionDenied)
	_, err = set(owner, 10001, 100)
	wantCode(t, "rollback rate above 100%", err, connect.CodeInvalidArgument)
	_, err = set(owner, 1000, 50)
	wantCode(t, "sample below 100", err, connect.CodeInvalidArgument)
	res, err := set(owner, 1000, 100)
	if err != nil || res.Msg.GetData().GetDeployment().GetGuardrail().GetMaxRollbackBasisPoints() != 1000 || res.Msg.GetData().GetDeployment().GetGuardrail().GetMinStarts() != 100 {
		t.Fatalf("set guardrail = %v %v", res, err)
	}

	// 99 started: under the sample, still active.
	report(60, 99, false)
	rollup(t)
	if st := state(); st != customerv1.DeploymentState_DEPLOYMENT_STATE_ACTIVE {
		t.Fatalf("state at 99 started = %v, want active (not enough data)", st)
	}

	// The 100th start reaches the sample; 30 of 100 rolled back is above 10%.
	report(99, 100, false)
	rollup(t)
	if st := state(); st != customerv1.DeploymentState_DEPLOYMENT_STATE_PAUSED {
		t.Fatalf("state after the guardrail tripped = %v, want paused", st)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'deployment.auto_pause' AND actor_type = 'system' AND target_id = $1", id); n != 1 {
		t.Fatalf("%d auto-pause audit events, want 1", n)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'deployment.guardrail' AND outcome = 'success'"); n != 1 {
		t.Fatalf("%d guardrail audit events, want 1", n)
	}
	// Paused means no new offers; the signed step is still the latest one.
	if code, body, _ := check(t, dl, checkBody(s, "staging", "install-new", 0)); code != 200 || body["status"] != "no_update" {
		t.Fatalf("check after the pause = %d %v, want no_update", code, body)
	}
	// Another rollup doesn't pause twice or touch anything else.
	report(100, 101, true)
	rollup(t)
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'deployment.auto_pause'"); n != 1 {
		t.Fatalf("%d auto-pause audit events after another rollup, want 1", n)
	}
}
