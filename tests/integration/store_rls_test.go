//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/platform/db"
)

// TestStoreTablesAreTenantScoped checks the three store tables (migration
// 00026) under forced RLS: a tenant sees and writes only its own rows, and
// each runtime role holds only the columns it needs.
func TestStoreTablesAreTenantScoped(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	ownerA, ownerB := newCustomer(t, "owner-a"), newCustomer(t, "owner-b")
	orgA := newOrgFor(t, orgClient(srv, ownerA), "Store A").GetId()
	orgB := newOrgFor(t, orgClient(srv, ownerB), "Store B").GetId()
	appA, _ := storeApp(t, srv, ownerA, orgA, customerv1.Framework_FRAMEWORK_NATIVE)
	appB, _ := storeApp(t, srv, ownerB, orgB, customerv1.Framework_FRAMEWORK_NATIVE)
	tokenA := mintToken(t, srv, ownerA, orgA, "store:read", "store:write")
	tokenB := mintToken(t, srv, ownerB, orgB, "store:read", "store:write")

	// One row in each table for org A: a release, a connection (the approval
	// rule) and an action request.
	if code, _ := rest(t, srv, "POST", "/v1/apps/"+appA.GetId()+"/store/releases", tokenA, report("upload", "android", "1.0.0", "10", "internal", "completed")); code != 201 {
		t.Fatalf("report = %d", code)
	}
	if _, err := storeClient(srv, ownerA).SetStoreProductionApproval(ctx, req(&customerv1.SetStoreProductionApprovalRequest{
		OrganizationId: orgA, AppId: appA.GetId(), Platform: customerv1.Platform_PLATFORM_ANDROID, Required: true})); err != nil {
		t.Fatal(err)
	}
	code, check := rest(t, srv, "POST", "/v1/apps/"+appA.GetId()+"/store/actions/check", tokenA,
		map[string]any{"platform": "android", "op": "complete", "track": "production", "versionCodes": []int{10}})
	if code != 200 || check["decision"] != "approval_required" {
		t.Fatalf("check = %d %v", code, check)
	}
	actionA := check["request"].(map[string]any)["id"].(string)

	// Org B's token can't reach org A's app or request.
	if code, _ := rest(t, srv, "GET", "/v1/apps/"+appA.GetId()+"/store/releases", tokenB, nil); code != 404 {
		t.Fatalf("org B listing org A's releases = %d, want 404", code)
	}
	if code, _ := rest(t, srv, "GET", "/v1/apps/"+appB.GetId()+"/store/actions/"+actionA, tokenB, nil); code != 404 {
		t.Fatalf("org B reading org A's request through its own app = %d, want 404", code)
	}

	// In org B's tenant context, org A's rows don't exist, and none can be written for org A.
	cust := pool(t, customerURL)
	for _, table := range []string{"store_releases", "store_connections", "store_actions"} {
		var n int
		err := db.InTenantTx(ctx, cust, uuid.MustParse(orgB), func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FROM "+table+" WHERE org_id = $1", orgA).Scan(&n)
		})
		if err != nil || n != 0 {
			t.Errorf("org B sees %d of org A's %s rows (%v)", n, table, err)
		}
		if n := countInOrg(t, orgA, "SELECT count(*) FROM "+table); n != 1 {
			t.Errorf("org A has %d %s rows, want 1", n, table)
		}
	}
	writes := map[string]string{
		"store_releases": `INSERT INTO store_releases (org_id, app_id, platform, version, build, track, status, source)
			VALUES ($1, $2, 'android', '9.9.9', '99', 'production', 'completed', 'cli')`,
		"store_connections": `INSERT INTO store_connections (org_id, app_id, platform, kind, created_by)
			VALUES ($1, $2, 'ios', 'app_store_connect', '` + ownerB.ID.String() + `')`,
		"store_actions": `INSERT INTO store_actions (org_id, app_id, platform, op, request, digest, production, approval_required, runner, state,
			requested_by_type, requested_by, requested_by_identity, expires_at)
			VALUES ($1, $2, 'android', 'complete', '\x7b7d', repeat('a', 64), true, true, 'cli', 'awaiting_approval', 'identity', gen_random_uuid(), gen_random_uuid(), now())`,
	}
	for table, stmt := range writes {
		if err := execInTenant(cust, uuid.MustParse(orgB), stmt, orgA, appA.GetId()); sqlState(err) != insufficientPrivilege {
			t.Errorf("org B writing an org A %s row: %v, want an RLS refusal", table, err)
		}
	}

	// Column grants: customer-api never reads a sealed key; the worker reads
	// it but not the hint; delivery-api reads only live releases' facts.
	org := uuid.MustParse(orgA)
	for role, stmt := range map[string]string{
		customerURL: "SELECT credential_sealed FROM store_connections",
		workerURL:   "SELECT credential_hint FROM store_connections",
		deliveryURL: "SELECT 1 FROM store_connections",
	} {
		if err := execInTenant(pool(t, role), org, stmt); sqlState(err) != insufficientPrivilege {
			t.Errorf("%s: %q = %v, want permission denied", role, stmt, err)
		}
	}
	for _, stmt := range []string{"SELECT 1 FROM store_actions", "SELECT source FROM store_releases", "UPDATE store_releases SET status = 'completed'"} {
		if err := execInTenant(pool(t, deliveryURL), org, stmt); sqlState(err) != insufficientPrivilege {
			t.Errorf("delivery-api: %q = %v, want permission denied", stmt, err)
		}
	}
	for _, stmt := range []string{"DELETE FROM store_releases", "DELETE FROM store_actions", "UPDATE store_actions SET digest = digest",
		"UPDATE store_connections SET kind = kind", "UPDATE audit_events SET outcome = 'success'"} {
		if err := execInTenant(cust, org, stmt); sqlState(err) != insufficientPrivilege {
			t.Errorf("customer-api: %q = %v, want permission denied", stmt, err)
		}
	}
	if err := execInTenant(pool(t, workerURL), org, "UPDATE store_actions SET request = request"); sqlState(err) != insufficientPrivilege {
		t.Errorf("the worker rewrote a request: %v", err)
	}
}
