//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"sync"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/patchpilot/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/platform/db"
	"github.com/sohantalukder/patchpilot/internal/signing"
)

func TestDeploymentSignatureThreats(t *testing.T) {
	srv := customerServer(t)
	startWorker(t)
	owner, ownerB := newCustomer(t, "owner"), newCustomer(t, "owner-b")
	org := newOrgFor(t, orgClient(srv, owner), "Deploy threats").GetId()
	orgB := newOrgFor(t, orgClient(srv, ownerB), "Deploy threats B").GetId()
	s := shipApp(t, srv, owner, org, newTrust(t), 1)
	b := shipApp(t, srv, ownerB, orgB, newTrust(t), 1)
	dep := createDeployment(t, srv, s, s.update, "staging", 10000)
	id := dep["id"].(string)
	step, payload := prepare(t, srv, s, id, map[string]any{"action": "activate", "basisPoints": 500})

	cases := []struct {
		name, want string
		env        json.RawMessage
	}{
		{"one payload byte altered", "signature", tamper(t, envelope(t, signing.DeploymentType, payload, s.keys.deploy))},
		{"signed by the content key", "threshold", envelope(t, signing.DeploymentType, payload, s.keys.content)},
		{"signed by the root key", "threshold", envelope(t, signing.DeploymentType, payload, s.keys.root)},
		{"signed by another tenant's deployment key", "threshold", envelope(t, signing.DeploymentType, payload, b.keys.deploy)},
		{"content payload type", "payload_type", envelope(t, signing.ContentType, payload, s.keys.deploy)},
		{"a private key instead", "never send private keys", json.RawMessage(`{"pem":"-----BEGIN PRIVATE KEY-----"}`)},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			code, body := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments/"+id+"/steps/"+step+"/signature", s.token, tt.env)
			if code != 400 || !strings.Contains(fmt.Sprint(body["detail"]), tt.want) {
				t.Fatalf("= %d %v, want 400 %q", code, body, tt.want)
			}
		})
	}
	if strings.Count(auditOutcomes(t, uuid.MustParse(org), "deployment.publish"), "failure") < 5 {
		t.Error("refused deployment signatures are not audited")
	}
	// Another tenant can't publish (or see) this step, even with a valid signature of its own.
	if code, _ := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments/"+id+"/steps/"+step+"/signature", b.token, envelope(t, signing.DeploymentType, payload, b.keys.deploy)); code != 404 {
		t.Errorf("org B publishing org A's step = %d, want 404", code)
	}

	// A newer prepared step discards the older one; the older one's signature can't be used.
	otherStep, otherPayload := prepare(t, srv, s, id, map[string]any{"action": "activate", "basisPoints": 1000})
	if code, body := publish(t, srv, s, id, step, payload, s.keys.deploy); code != 409 || !strings.Contains(fmt.Sprint(body["detail"]), "discarded") {
		t.Fatalf("publishing a replaced step = %d %v", code, body)
	}
	if code, body := publish(t, srv, s, id, otherStep, payload, s.keys.deploy); code != 400 || !strings.Contains(fmt.Sprint(body["detail"]), "not this step") {
		t.Fatalf("another step's document = %d %v", code, body)
	}

	// Two clients publish the same step at once: exactly one wins.
	var wg sync.WaitGroup
	codes := make([]int, 4)
	env := envelope(t, signing.DeploymentType, otherPayload, s.keys.deploy)
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _ = rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments/"+id+"/steps/"+otherStep+"/signature", s.token, env)
		}()
	}
	wg.Wait()
	wins := 0
	for _, c := range codes {
		switch c {
		case 200:
			wins++
		case 409:
		default:
			t.Fatalf("concurrent publish codes %v", codes)
		}
	}
	if wins != 1 {
		t.Fatalf("concurrent publish: %d winners (%v), want exactly 1", wins, codes)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM deployment_steps WHERE deployment_id = $1 AND status = 'published'", id); n != 1 {
		t.Fatalf("%d published steps after the race", n)
	}
}

func TestDeploymentScopeAndGenerationLimits(t *testing.T) {
	srv := customerServer(t)
	startWorker(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Deploy limits").GetId()
	s := shipApp(t, srv, owner, org, newTrust(t), 1)

	// A root whose deployment keys may only sign for staging.
	rotated := newTrust(t)
	r2 := signing.Root{}
	_ = json.Unmarshal(rootPayload(t, s.app, 2, yearFromNow(), rotated), &r2)
	r2.Roles.Deployment.Channels = []string{"staging"}
	b2, _ := json.Marshal(r2)
	if code, body := rest(t, srv, "POST", "/v1/apps/"+s.app+"/roots", s.token, envelope(t, signing.RootType, b2, s.keys.root, rotated.root)); code != 201 {
		t.Fatalf("staging-only root = %d %v", code, body)
	}
	s.keys = rotated
	approver := newCustomer(t, "approver")
	join(t, srv, owner, org, approver, customerv1.Role_ROLE_APPROVER)
	prod := createDeployment(t, srv, s, s.update, "production", 10000)
	approve(t, srv, approver, s, prod)
	step, payload := prepare(t, srv, s, prod["id"].(string), map[string]any{"action": "activate", "basisPoints": 100})
	if code, body := publish(t, srv, s, prod["id"].(string), step, payload, s.keys.deploy); code != 400 || !strings.Contains(fmt.Sprint(body["detail"]), "scope") {
		t.Fatalf("production step under a staging-only root = %d %v", code, body)
	}

	// Generations run out at the int64 maximum instead of wrapping.
	staging := createDeployment(t, srv, s, s.update, "staging", 10000)
	sid := staging["id"].(string)
	withoutTrigger(t, org, "deployment_targets", "deployment_targets_guard", `UPDATE deployment_targets SET generation = $1
		WHERE org_id = $2 AND app_id = $3 AND channel_id = (SELECT id FROM channels WHERE org_id = $2 AND app_id = $3 AND name = 'staging')`,
		int64(math.MaxInt64-2), org, s.app)
	if st := rollout(t, srv, s, sid, 10000); st["generation"] != float64(math.MaxInt64-1) {
		t.Fatalf("high generation step = %v", st["generation"])
	}
	if code, body := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments/"+sid+"/steps", s.token, map[string]any{"action": "activate", "basisPoints": 10000}); code != 409 || !strings.Contains(fmt.Sprint(body["detail"]), "every generation") {
		t.Fatalf("step past the last generation = %d %v", code, body)
	}
}

func TestDeploymentRolesScopesAndStaff(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	startWorker(t)
	owner, viewer, manager := newCustomer(t, "owner"), newCustomer(t, "viewer"), newCustomer(t, "manager")
	org := newOrgFor(t, orgClient(srv, owner), "Deploy roles").GetId()
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	join(t, srv, owner, org, manager, customerv1.Role_ROLE_RELEASE_MANAGER)
	s := shipApp(t, srv, owner, org, newTrust(t), 1)

	_, err := deploymentClient(srv, viewer).CreateDeployment(ctx, req(&customerv1.CreateDeploymentRequest{OrganizationId: org, AppId: s.app, UpdateId: s.update, Channel: "production", MaxBasisPoints: 100}))
	wantCode(t, "viewer creating a deployment", err, connect.CodePermissionDenied)
	res, err := deploymentClient(srv, manager).CreateDeployment(ctx, req(&customerv1.CreateDeploymentRequest{OrganizationId: org, AppId: s.app, UpdateId: s.update, Channel: "production", MaxBasisPoints: 100}))
	if err != nil {
		t.Fatalf("release manager creating a deployment: %v", err)
	}
	d := res.Msg.GetDeployment()
	_, err = deploymentClient(srv, manager).DecideDeployment(ctx, req(&customerv1.DecideDeploymentRequest{OrganizationId: org, AppId: s.app, DeploymentId: d.GetId(), ApprovalDigest: d.GetApprovalDigest(), Approve: true}))
	wantCode(t, "release manager approving", err, connect.CodePermissionDenied)
	readOnly := mintToken(t, srv, owner, org, "apps:read")
	if code, _ := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments", readOnly, map[string]any{"updateId": s.update, "channel": "staging", "maxBasisPoints": 100}); code != 403 {
		t.Errorf("token without deployments:write = %d, want 403", code)
	}
	// Unsigned updates can't be deployed.
	draftOnly := draftBody(s.runtime, file("index.android.bundle", verifiedArtifact(t, srv, s.token, s.app, "hermes_bundle", hermesFile("unsigned"))))
	_, dr := rest(t, srv, "POST", "/v1/apps/"+s.app+"/updates", s.token, draftOnly)
	if code, body := rest(t, srv, "POST", "/v1/apps/"+s.app+"/deployments", s.token, map[string]any{"updateId": dr["id"], "channel": "staging", "maxBasisPoints": 100}); code != 400 || !strings.Contains(fmt.Sprint(body["detail"]), "not signed") {
		t.Errorf("deploying an unsigned update = %d %v", code, body)
	}

	// Staff can't publish: the staff API serves no deployment routes, REST or RPC.
	staff := staffServer(t, "mfa")
	for _, path := range []string{"/v1/apps/" + s.app + "/deployments", "/patchpilot.customer.v1.DeploymentService/CreateDeployment", "/patchpilot.customer.v1.DeploymentService/DecideDeployment"} {
		res, err := staff.Client().Post(staff.URL+path, "application/json", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusNotFound {
			t.Errorf("staff API %s = %d, want 404", path, res.StatusCode)
		}
	}
}

func TestDeliveryIsolationAndLimits(t *testing.T) {
	srv, dl := customerServer(t), deliveryServer(t)
	startWorker(t)
	owner, ownerB := newCustomer(t, "owner"), newCustomer(t, "owner-b")
	org := newOrgFor(t, orgClient(srv, owner), "Delivery A").GetId()
	orgB := newOrgFor(t, orgClient(srv, ownerB), "Delivery B").GetId()
	s := shipApp(t, srv, owner, org, newTrust(t), 1)
	b := shipApp(t, srv, ownerB, orgB, newTrust(t), 1)
	rollout(t, srv, s, createDeployment(t, srv, s, s.update, "staging", 10000)["id"].(string), 10000)
	rollout(t, srv, b, createDeployment(t, srv, b, b.update, "staging", 10000)["id"].(string), 10000)

	// Each tenant gets its own content; mixing one tenant's org with another's app finds nothing.
	_, a, _ := check(t, dl, checkBody(s, "staging", "install-a-0001", 0))
	_, bb, _ := check(t, dl, checkBody(b, "staging", "install-b-0001", 0))
	if deviceVerify(t, s, a, "staging", 0).UpdateID != s.update || deviceVerify(t, b, bb, "staging", 0).UpdateID != b.update {
		t.Fatal("a tenant got another tenant's deployment")
	}
	mixed := checkBody(s, "staging", "install-mixed-01", 0)
	mixed["organizationId"] = orgB
	if _, m, _ := check(t, dl, mixed); m["status"] != "no_update" {
		t.Fatalf("org B with org A's app = %v", m)
	}
	wrongRuntime := checkBody(s, "staging", "install-a-0002", 0)
	wrongRuntime["runtimeId"] = b.runtime
	if _, m, _ := check(t, dl, wrongRuntime); m["status"] != "no_update" {
		t.Fatalf("another app's runtime = %v", m["status"])
	}

	for name, body := range map[string]map[string]any{
		"protocol 2":          func() map[string]any { x := checkBody(s, "staging", "install-a-0003", 0); x["protocol"] = 2; return x }(),
		"short installation":  checkBody(s, "staging", "x", 0),
		"negative generation": checkBody(s, "staging", "install-a-0004", -1),
		"unknown field":       func() map[string]any { x := checkBody(s, "staging", "install-a-0005", 0); x["debug"] = true; return x }(),
		"bad channel":         checkBody(s, "Staging!", "install-a-0006", 0),
	} {
		if code, _, _ := check(t, dl, body); code != 400 {
			t.Errorf("%s: code %d, want 400", name, code)
		}
	}

	// Per-installation rate limit: 30 a minute.
	limited := 0
	for range 31 {
		if code, _, _ := check(t, dl, checkBody(s, "staging", "install-hammer-01", 0)); code == 429 {
			limited++
		}
	}
	if limited != 1 {
		t.Fatalf("%d of 31 rapid checks limited, want 1", limited)
	}

	// An expired step is never served.
	withoutTrigger(t, org, "deployment_steps", "deployment_steps_guard", "UPDATE deployment_steps SET expires_at = now() - interval '1 second' WHERE org_id = $1", org)
	if _, m, _ := check(t, dl, checkBody(s, "staging", "install-a-0007", 0)); m["status"] != "no_update" {
		t.Fatalf("expired step served: %v", m["status"])
	}
}

func TestDeploymentDatabaseGuards(t *testing.T) {
	srv := customerServer(t)
	startWorker(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Deploy guards").GetId()
	s := shipApp(t, srv, owner, org, newTrust(t), 1)
	id := createDeployment(t, srv, s, s.update, "staging", 10000)["id"].(string)
	rollout(t, srv, s, id, 10000)
	customers, orgID := pool(t, customerURL), uuid.MustParse(org)

	if err := execInTenant(customers, orgID, "UPDATE deployment_steps SET signer_keyids = ARRAY[$2] WHERE deployment_id = $1", id, strings.Repeat("0", 64)); sqlState(err) != "23514" {
		t.Errorf("changing a published step: %v, want 23514", err)
	}
	if err := execInTenant(customers, orgID, "UPDATE deployment_steps SET payload = 'x' WHERE deployment_id = $1", id); sqlState(err) != insufficientPrivilege {
		t.Errorf("rewriting a step payload: %v, want 42501", err)
	}
	if err := execInTenant(customers, orgID, "UPDATE deployment_targets SET generation = generation + 5 WHERE org_id = $1", org); sqlState(err) != "23514" {
		t.Errorf("jumping a target generation: %v, want 23514", err)
	}
	if err := execInTenant(customers, orgID, "UPDATE deployments SET decided_by = requested_by_identity, decided_at = now() WHERE id = $1", id); sqlState(err) != "23514" {
		t.Errorf("approving one's own deployment in SQL: %v, want 23514", err)
	}
	if err := execInTenant(customers, orgID, "UPDATE deployments SET max_basis_points = 10000 WHERE id = $1", id); sqlState(err) != insufficientPrivilege {
		t.Errorf("widening an approved envelope: %v, want 42501", err)
	}
	deliveries := pool(t, deliveryURL)
	if err := execInTenant(deliveries, orgID, "UPDATE deployments SET state = 'active' WHERE id = $1", id); sqlState(err) != insufficientPrivilege {
		t.Errorf("delivery role writing: %v, want 42501", err)
	}
	var n int
	if err := deliveries.QueryRow(context.Background(), "SELECT count(*) FROM deployment_steps").Scan(&n); err != nil || n != 0 {
		t.Errorf("delivery role without tenant context sees %d steps (%v)", n, err)
	}
}

// withoutTrigger runs one statement as the schema owner with a guard trigger
// off, all in one transaction (the DDL lock keeps other tests out meanwhile).
func withoutTrigger(t *testing.T, org, table, trigger, sql string, args ...any) {
	t.Helper()
	ctx := context.Background()
	err := db.InTenantTx(ctx, pool(t, ownerURL), uuid.MustParse(org), func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "ALTER TABLE "+table+" DISABLE TRIGGER "+trigger); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, sql, args...); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "ALTER TABLE "+table+" ENABLE TRIGGER "+trigger)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
