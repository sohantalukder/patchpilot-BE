//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/signing"
)

// TestDeploymentApprovalRolloutAndWithdraw walks one deployment through the
// P5 gate: staged, approved by someone else after step-up, rolled out in
// steps, paused, resumed and withdrawn, checking the delivery answer each time.
func TestDeploymentApprovalRolloutAndWithdraw(t *testing.T) {
	ctx := context.Background()
	srv, dl := customerServer(t), deliveryServer(t)
	startWorker(t)
	owner, approver, developer := newCustomer(t, "owner"), newCustomer(t, "approver"), newCustomer(t, "developer")
	org := newOrgFor(t, orgClient(srv, owner), "Deployments").GetId()
	join(t, srv, owner, org, approver, customerv1.Role_ROLE_APPROVER)
	join(t, srv, owner, org, developer, customerv1.Role_ROLE_DEVELOPER)
	s := shipApp(t, srv, owner, org, newTrust(t), 1)

	dep := createDeployment(t, srv, s, s.update, "production", 2500)
	id := dep["id"].(string)
	if dep["state"] != "awaiting_approval" || dep["approvalRequired"] != true {
		t.Fatalf("deployment = %v, want awaiting approval on the protected channel", dep)
	}
	if code, b := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments/"+id+"/steps", s.token, map[string]any{"action": "activate", "basisPoints": 100}); code != 409 {
		t.Fatalf("step before approval = %d %v", code, b)
	}

	decide := func(p person, digest string) error {
		_, err := deploymentClient(srv, p).DecideDeployment(ctx, req(&customerv1.DecideDeploymentRequest{OrganizationId: org, AppId: s.app, DeploymentId: id, ApprovalDigest: digest, Approve: true}))
		return err
	}
	digest := dep["approvalDigest"].(string)
	wantCode(t, "requester approving their own request", decide(owner, digest), connect.CodePermissionDenied)
	wantCode(t, "developer approving", decide(developer, digest), connect.CodePermissionDenied)
	wantCode(t, "approver with another digest", decide(approver, strings.Repeat("0", 64)), connect.CodeInvalidArgument)
	ageSession(t, approver, "1 hour")
	wantCode(t, "approver without a recent sign-in", decide(approver, digest), connect.CodeFailedPrecondition)
	ageSession(t, approver, "0 seconds")
	if err := decide(approver, digest); err != nil {
		t.Fatalf("approve: %v", err)
	}
	wantCode(t, "approving twice", decide(approver, digest), connect.CodeAborted)

	// Above the approved envelope needs a new deployment.
	if code, b := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments/"+id+"/steps", s.token, map[string]any{"action": "activate", "basisPoints": 5000}); code != 400 || !strings.Contains(fmt.Sprint(b["detail"]), "at most 2500") {
		t.Fatalf("step above the approved maximum = %d %v", code, b)
	}
	if code, b := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments/"+id+"/resume", s.token, nil); code != 409 || !strings.Contains(fmt.Sprint(b["detail"]), "approved, not paused") {
		t.Fatalf("resuming a deployment that never ran = %d %v", code, b)
	}
	if st := rollout(t, srv, s, id, 1000); st["generation"] != float64(1) || st["status"] != "published" {
		t.Fatalf("first step = %v", st)
	}

	// Server and signing.Bucket agree on who is in the 10% cohort.
	seed := rolloutSeed(t, srv, s, id)
	cohort := map[string]bool{}
	served := 0
	for i := range 400 {
		inst := fmt.Sprintf("install-%04d", i)
		code, a, h := check(t, dl, checkBody(s, "production", inst, 0))
		if code != 200 || h.Get("Cache-Control") != "no-store" {
			t.Fatalf("check = %d %v (Cache-Control %q)", code, a, h.Get("Cache-Control"))
		}
		in := signing.Eligible(signing.Bucket(s.app, "production", seed, inst), 1000)
		if (a["status"] == "update_available") != in {
			t.Fatalf("%s: answer %v but bucket says eligible=%v", inst, a["status"], in)
		}
		if in {
			cohort[inst] = true
			served++
		}
	}
	if served < 20 || served > 64 {
		t.Fatalf("%d of 400 installations at 10%%", served)
	}
	var first string
	for inst := range cohort {
		first = inst
		break
	}
	_, a, _ := check(t, dl, checkBody(s, "production", first, 0))
	if d := deviceVerify(t, s, a, "production", 0); d.Generation != 1 || d.RolloutBasisPoints != 1000 {
		t.Fatalf("verified deployment = %+v", d)
	}
	if _, a, _ := check(t, dl, checkBody(s, "production", first, 1)); a["status"] != "no_update" {
		t.Fatalf("device already at generation 1 = %v", a["status"])
	}

	// Expanding within the envelope needs no new approval and keeps the cohort.
	rollout(t, srv, s, id, 2500)
	for inst := range cohort {
		if _, a, _ := check(t, dl, checkBody(s, "production", inst, 1)); a["status"] != "update_available" {
			t.Fatalf("%s left the rollout when it grew: %v", inst, a["status"])
		}
	}

	// Pause stops offering it; resume offers it again.
	if code, b := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments/"+id+"/pause", s.token, nil); code != 200 || b["state"] != "paused" {
		t.Fatalf("pause = %d %v", code, b)
	}
	if _, a, _ := check(t, dl, checkBody(s, "production", first, 0)); a["status"] != "no_update" {
		t.Fatalf("paused deployment offered: %v", a["status"])
	}
	if code, b := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments/"+id+"/resume", s.token, nil); code != 200 || b["state"] != "active" {
		t.Fatalf("resume = %d %v", code, b)
	}
	if _, a, _ := check(t, dl, checkBody(s, "production", first, 0)); a["status"] != "update_available" {
		t.Fatalf("resumed deployment not offered: %v", a["status"])
	}

	// Withdraw: a signed, higher generation that every installation gets.
	step, payload := prepare(t, srv, s, id, map[string]any{"action": "withdraw"})
	if code, b := publish(t, srv, s, id, step, payload, s.keys.deploy); code != 200 || b["action"] != "withdraw" || b["generation"] != float64(3) {
		t.Fatalf("withdraw = %d %v", code, b)
	}
	_, a, _ = check(t, dl, checkBody(s, "production", "install-not-in-any-cohort", 2))
	if a["status"] != "withdrawn" || a["deployment"] == nil {
		t.Fatalf("after withdraw = %v", a)
	}
	if _, a, _ := check(t, dl, checkBody(s, "production", first, 3)); a["status"] != "no_update" {
		t.Fatalf("device that saw the withdrawal = %v", a["status"])
	}
	got, err := deploymentClient(srv, developer).GetDeployment(ctx, req(&customerv1.GetDeploymentRequest{OrganizationId: org, AppId: s.app, DeploymentId: id}))
	if err != nil || got.Msg.GetData().GetDeployment().GetState() != customerv1.DeploymentState_DEPLOYMENT_STATE_WITHDRAWN || len(got.Msg.GetData().GetSteps()) != 3 {
		t.Fatalf("GetDeployment = %v, %v", got, err)
	}

	actions := auditActions(t, uuid.MustParse(org), uuid.MustParse(id))
	for _, want := range []string{"deployment.create", "deployment.approve", "deployment.step", "deployment.publish", "deployment.pause", "deployment.resume"} {
		if !strings.Contains(actions, want) {
			t.Errorf("audit %q lacks %s", actions, want)
		}
	}
	if !strings.Contains(auditOutcomes(t, uuid.MustParse(org), "deployment.approve"), "denied") {
		t.Error("refused approvals are not audited")
	}
}

// TestUnprotectedChannelAndRollback: staging needs no approval; a rollback is
// a new deployment with a higher generation and a compatible data schema.
func TestUnprotectedChannelAndRollback(t *testing.T) {
	srv, dl := customerServer(t), deliveryServer(t)
	startWorker(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Rollback").GetId()
	s := shipApp(t, srv, owner, org, newTrust(t), 1)

	first := createDeployment(t, srv, s, s.update, "staging", 10000)
	if first["state"] != "approved" || first["approvalRequired"] != false {
		t.Fatalf("staging deployment = %v, want approved without approval", first)
	}
	rollout(t, srv, s, first["id"].(string), 10000)

	newer, _, _ := signedUpdate(t, srv, s, "v2", 2)
	second := createDeployment(t, srv, s, newer, "staging", 10000)
	rollout(t, srv, s, second["id"].(string), 10000)
	_, a, _ := check(t, dl, checkBody(s, "staging", "install-rollback", 1))
	if d := deviceVerify(t, s, a, "staging", 1); d.UpdateID != newer || d.Generation != 2 {
		t.Fatalf("serving %+v, want the newer update at generation 2", d)
	}
	if _, b := rest(t, srv, "GET", "/v1/apps/"+s.app+"/deployments/"+first["id"].(string), s.token, nil); b["state"] != "superseded" {
		t.Fatalf("first deployment = %v, want superseded", b["state"])
	}

	// v1 reads schemas up to 1, but v2 may have written schema 2: rolling back to v1 is refused.
	code, b := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments", s.token, map[string]any{"updateId": s.update, "channel": "staging", "maxBasisPoints": 10000})
	if code != 400 || !strings.Contains(fmt.Sprint(b["detail"]), "schema") {
		t.Fatalf("incompatible rollback = %d %v", code, b)
	}
	// A rebuilt v1 that reads schema 2 is a valid rollback, at a higher generation.
	safe, _, _ := signedUpdate(t, srv, s, "v1-again", 2)
	back := createDeployment(t, srv, s, safe, "staging", 10000)
	rollout(t, srv, s, back["id"].(string), 10000)
	_, a, _ = check(t, dl, checkBody(s, "staging", "install-rollback", 2))
	if d := deviceVerify(t, s, a, "staging", 2); d.UpdateID != safe || d.Generation != 3 {
		t.Fatalf("serving %+v, want the rollback at generation 3", d)
	}
}

// rolloutSeed reads a deployment's seed from its latest published document.
func rolloutSeed(t *testing.T, srv *httptest.Server, s *shipped, dep string) string {
	t.Helper()
	_, d := rest(t, srv, "GET", "/v1/apps/"+s.app+"/deployments/"+dep, s.token, nil)
	for _, raw := range d["steps"].([]any) {
		st := raw.(map[string]any)
		if st["status"] != "published" {
			continue
		}
		b, _ := json.Marshal(st["envelope"])
		env, err := signing.ParseEnvelope(b, signing.MaxDeploymentEnvelope)
		if err != nil {
			t.Fatal(err)
		}
		payload, _ := env.PayloadBytes()
		doc, err := signing.ParseDeployment(payload)
		if err != nil {
			t.Fatal(err)
		}
		return doc.RolloutSeed
	}
	t.Fatal("no published step")
	return ""
}

// ageSession makes p's sign-in look older (for step-up tests).
func ageSession(t *testing.T, p person, age string) {
	t.Helper()
	_, err := pool(t, ownerURL).Exec(context.Background(), "UPDATE auth.sessions SET auth_time = now() - $2::interval WHERE token_hash = $1", tokenHash(p.Token), age)
	if err != nil {
		t.Fatal(err)
	}
}
