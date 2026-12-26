//go:build integration

package integration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// TestStoreProductionApprovalFromTheCLI covers the CLI-only approval flow
// (ADR-0031 §3): a production step asks first, a second member approves it
// with step-up and the exact digest, the CLI uses the approval once and
// reports how it went. Outside production, or with the rule off, it's allowed.
func TestStoreProductionApprovalFromTheCLI(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	owner, approver, viewer := newCustomer(t, "owner"), newCustomer(t, "approver"), newCustomer(t, "viewer")
	org := newOrgFor(t, orgClient(srv, owner), "Store approvals").GetId()
	join(t, srv, owner, org, approver, customerv1.Role_ROLE_APPROVER)
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	app, _ := storeApp(t, srv, owner, org, customerv1.Framework_FRAMEWORK_REACT_NATIVE)
	base := "/v1/apps/" + app.GetId() + "/store/actions"
	token := mintToken(t, srv, owner, org, "store:read", "store:write")
	readToken := mintToken(t, srv, owner, org, "store:read")
	rollout := map[string]any{"platform": "android", "op": "rollout", "track": "production", "versionCodes": []int{130}, "userFraction": 0.2}
	ask := func(body map[string]any) map[string]any {
		t.Helper()
		code, out := rest(t, srv, "POST", base+"/check", token, body)
		if code != 200 {
			t.Fatalf("check = %d %v", code, out)
		}
		return out
	}

	// Not production: allowed, nothing to approve.
	if out := ask(map[string]any{"platform": "android", "op": "promote", "track": "beta", "versionCodes": []int{130}}); out["decision"] != "allowed" || out["request"] != nil {
		t.Fatalf("beta promote = %v", out)
	}
	if code, _ := rest(t, srv, "POST", base+"/check", readToken, rollout); code != 403 {
		t.Fatalf("check with store:read = %d, want 403", code)
	}
	if code, _ := rest(t, srv, "POST", base+"/check", token, map[string]any{"platform": "android", "op": "rollout", "track": "production", "versionCodes": []int{130}}); code != 400 {
		t.Fatalf("a rollout without a share = %d, want 400", code)
	}

	// Production: a request, bound by its digest to the canonical action.
	out := ask(rollout)
	r := out["request"].(map[string]any)
	id, digest := r["id"].(string), r["approvalDigest"].(string)
	sum := sha256.Sum256([]byte(r["canonicalRequest"].(string)))
	var canonical map[string]any
	_ = json.Unmarshal([]byte(r["canonicalRequest"].(string)), &canonical)
	if out["decision"] != "approval_required" || r["state"] != "awaiting_approval" || r["runner"] != "cli" || !r["production"].(bool) ||
		hex.EncodeToString(sum[:]) != digest || canonical["requestedBy"] != owner.ID.String() || canonical["appId"] != app.GetId() || canonical["userFraction"] != 0.2 {
		t.Fatalf("request = %v (canonical %v)", r, canonical)
	}
	claim := func(dig string) (int, map[string]any) {
		return rest(t, srv, "POST", base+"/"+id+"/claim", token, map[string]any{"approvalDigest": dig})
	}
	if code, _ := claim(digest); code != 409 {
		t.Fatalf("claim before approval = %d, want 409", code)
	}

	// Deciding: not the requester (the token's creator), fresh sign-in, the exact digest.
	decide := func(p person, actionID, dig string, approve bool) (*connect.Response[customerv1.DecideStoreActionResponse], error) {
		return storeClient(srv, p).DecideStoreAction(ctx, req(&customerv1.DecideStoreActionRequest{OrganizationId: org, AppId: app.GetId(),
			ActionId: actionID, ApprovalDigest: dig, Approve: approve}))
	}
	_, err := decide(owner, id, digest, true)
	wantCode(t, "the requester approving", err, connect.CodePermissionDenied)
	_, err = decide(viewer, id, digest, true)
	wantCode(t, "a viewer approving", err, connect.CodePermissionDenied)
	_, err = decide(approver, id, strings.Repeat("0", 64), true)
	wantCode(t, "approving another digest", err, connect.CodeInvalidArgument)
	_, err = decide(staleCustomerSession(t, approver), id, digest, true)
	wantCode(t, "approving without step-up", err, connect.CodeFailedPrecondition)
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'store_action.approve' AND outcome = 'denied'"); n != 3 {
		t.Fatalf("refused approvals audited %d times, want 3 (requester, viewer, step-up)", n)
	}
	list, err := storeClient(srv, owner).ListStoreActions(ctx, req(&customerv1.ListStoreActionsRequest{OrganizationId: org, AppId: app.GetId()}))
	if err != nil || len(list.Msg.GetData().GetActions()) != 1 || !list.Msg.GetData().GetActions()[0].GetRequestedByMe() {
		t.Fatalf("owner's list = %v %v", list, err)
	}
	ok, err := decide(approver, id, digest, true)
	if err != nil || ok.Msg.GetData().GetAction().GetState() != "approved" || ok.Msg.GetData().GetAction().GetRequestedByMe() {
		t.Fatalf("approve = %v %v", ok, err)
	}
	_, err = decide(approver, id, digest, true)
	wantCode(t, "approving twice", err, connect.CodeAborted)

	// The CLI uses it once, with the digest, and reports the outcome.
	if code, _ := claim(strings.Repeat("0", 64)); code != 400 {
		t.Fatalf("claim with another digest = %d, want 400", code)
	}
	code, used := claim(digest)
	action, _ := used["action"].(map[string]any)
	if code != 200 || used["state"] != "executing" || action["op"] != "rollout" || action["track"] != "production" || action["userFraction"] != 0.2 {
		t.Fatalf("claim = %d %v", code, used)
	}
	if code, _ := claim(digest); code != 409 {
		t.Fatalf("second claim = %d, want 409", code)
	}
	code, done := rest(t, srv, "POST", base+"/"+id+"/finish", token, map[string]any{"outcome": "succeeded", "message": "rolled out\nwith ppat_abcdefghijklmnop by mistake"})
	if code != 200 || done["state"] != "succeeded" || strings.Contains(done["result"].(string), "ppat_abcdef") || strings.Contains(done["result"].(string), "\n") {
		t.Fatalf("finish = %d %v", code, done)
	}
	if code, _ := rest(t, srv, "POST", base+"/"+id+"/finish", token, map[string]any{"outcome": "failed"}); code != 409 {
		t.Fatalf("finishing twice = %d, want 409", code)
	}
	if code, got := rest(t, srv, "GET", base+"/"+id, readToken, nil); code != 200 || got["state"] != "succeeded" {
		t.Fatalf("get = %d %v", code, got)
	}
	for action, want := range map[string]int{"store_action.request": 1, "store_action.approve": 1, "store_action.claim": 1, "store_action.finish": 1} {
		if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = $1 AND outcome = 'success' AND target_id = $2", action, id); n != want {
			t.Errorf("%s audited %d times, want %d", action, n, want)
		}
	}

	// A rejected request and an expired one can't be used.
	rejected := ask(rollout)["request"].(map[string]any)
	if _, err := decide(approver, rejected["id"].(string), rejected["approvalDigest"].(string), false); err != nil {
		t.Fatal(err)
	}
	if code, _ := rest(t, srv, "POST", base+"/"+rejected["id"].(string)+"/claim", token, map[string]any{"approvalDigest": rejected["approvalDigest"]}); code != 409 {
		t.Fatalf("claiming a rejected request = %d, want 409", code)
	}
	expired := ask(rollout)["request"].(map[string]any)
	if err := execInTenant(pool(t, ownerURL), uuid.MustParse(org), "UPDATE store_actions SET expires_at = now() - interval '1 minute' WHERE id = $1", expired["id"]); err != nil {
		t.Fatal(err)
	}
	_, err = decide(approver, expired["id"].(string), expired["approvalDigest"].(string), true)
	wantCode(t, "approving an expired request", err, connect.CodeAborted)
	if code, got := rest(t, srv, "GET", base+"/"+expired["id"].(string), token, nil); code != 200 || got["state"] != "expired" {
		t.Fatalf("expired request = %d %v", code, got)
	}

	// iOS steps are production steps; with the owner's rule off, production is allowed.
	ios := map[string]any{"platform": "ios", "op": "submit", "appVersion": "1.3.0", "build": "45", "phased": true}
	if out := ask(ios); out["decision"] != "approval_required" {
		t.Fatalf("iOS submit = %v", out)
	}
	if _, err := storeClient(srv, owner).SetStoreProductionApproval(ctx, req(&customerv1.SetStoreProductionApprovalRequest{
		OrganizationId: org, AppId: app.GetId(), Platform: customerv1.Platform_PLATFORM_ANDROID, Required: false})); err != nil {
		t.Fatal(err)
	}
	if out := ask(rollout); out["decision"] != "allowed" {
		t.Fatalf("production with the rule off = %v", out)
	}
	if out := ask(ios); out["decision"] != "approval_required" {
		t.Fatalf("the rule is per platform; iOS = %v", out)
	}
}
