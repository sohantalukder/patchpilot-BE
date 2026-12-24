//go:build integration

package integration

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sohantalukder/patchpilot/internal/domain/artifacts"
	"github.com/sohantalukder/patchpilot/internal/platform/db"
)

func TestArtifactUploadIsVerifiedAndImmutable(t *testing.T) {
	srv := customerServer(t)
	startWorker(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Artifacts").GetId()
	app := newApp(t, srv, owner, org, slugFor("art")).GetId()
	token := mintToken(t, srv, owner, org, "apps:read", "artifacts:write")

	bundle := hermesFile("bytecode body")
	id := upload(t, srv, token, app, "hermes_bundle", bundle, bundle)
	a := settled(t, srv, token, app, id)
	if a["status"] != "verified" || a["mediaType"] != "application/vnd.hermes-bytecode" || a["bytecodeVersion"] != float64(96) || a["verifyTime"] == nil {
		t.Fatalf("artifact = %v, want a verified Hermes bundle, bytecode 96", a)
	}
	key := artifacts.VerifiedKey(uuid.MustParse(org), sha256Hex(bundle))
	if got, err := readVerified(t, key); err != nil || !bytes.Equal(got, bundle) {
		t.Fatalf("verified object = %q, %v; want the uploaded bytes", got, err)
	}

	// Same content again: no upload, same artifact; completing again is harmless.
	code, again := intent(t, srv, token, app, "hermes_bundle", bundle)
	if code != 200 || again["upload"] != nil || again["artifact"].(map[string]any)["id"] != id {
		t.Fatalf("intent for verified content = %d %v, want the same artifact without an upload", code, again)
	}
	if code, a := rest(t, srv, "POST", "/v1/apps/"+app+"/artifacts/"+id+"/complete", token, nil); code != 200 || a["status"] != "verified" {
		t.Fatalf("complete again = %d %v", code, a)
	}

	// Writing other bytes to the verified key is refused; the object stays as it was.
	created, err := testStore(t, "pp-worker").PutVerified(context.Background(), key, bytes.NewReader([]byte("other")), 5)
	if err != nil || created {
		t.Fatalf("PutVerified over existing = %v, %v; want not created", created, err)
	}
	if got, _ := readVerified(t, key); !bytes.Equal(got, bundle) {
		t.Fatal("verified object changed")
	}

	// The staging copy is gone once verified.
	if _, err := testStore(t, "pp-worker").ReadStaged(context.Background(), artifacts.StagingKey(uuid.MustParse(org), uuid.MustParse(id)), &bytes.Buffer{}, 100); err == nil {
		t.Fatal("staged object still there after verification")
	}

	actions := auditActions(t, uuid.MustParse(org), uuid.MustParse(id))
	for _, want := range []string{"artifact.intent", "artifact.complete", "artifact.verify"} {
		if !strings.Contains(actions, want) {
			t.Errorf("audit actions %q lack %s", actions, want)
		}
	}
}

func TestArtifactRejections(t *testing.T) {
	srv := customerServer(t)
	startWorker(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Rejects").GetId()
	app := newApp(t, srv, owner, org, slugFor("rej")).GetId()
	token := mintToken(t, srv, owner, org, "apps:read", "artifacts:write")

	declared := []byte(`{"greeting":"hello"}`)
	tampered := []byte(`{"greeting":"hellp"}`) // one byte changed, same length
	tests := []struct {
		name, kind, reason string
		declared, sent     []byte
	}{
		{"one byte altered", "asset", "does not match the declared SHA-256", declared, tampered},
		{"plain JavaScript as a bundle", "hermes_bundle", "not Hermes bytecode", []byte("console.log('hi');"), []byte("console.log('hi');")},
		{"APK as an asset", "asset", "unsupported asset type", []byte("PK\x03\x04 apk"), []byte("PK\x03\x04 apk")},
		{"bytecode as an asset", "asset", "only accepted as a bundle", hermesFile("x"), hermesFile("x")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id := upload(t, srv, token, app, tt.kind, tt.declared, tt.sent)
			a := settled(t, srv, token, app, id)
			if a["status"] != "rejected" || !strings.Contains(a["rejectReason"].(string), tt.reason) {
				t.Fatalf("artifact = %v, want rejected with %q", a, tt.reason)
			}
		})
	}

	// Completing without uploading anything is rejected too.
	empty := []byte("never sent")
	_, in := intent(t, srv, token, app, "asset", empty)
	id := in["artifact"].(map[string]any)["id"].(string)
	rest(t, srv, "POST", "/v1/apps/"+app+"/artifacts/"+id+"/complete", token, nil)
	if a := settled(t, srv, token, app, id); a["status"] != "rejected" || a["rejectReason"] != "nothing was uploaded" {
		t.Fatalf("artifact = %v, want rejected: nothing was uploaded", a)
	}

	// A rejected upload can be retried with the right bytes.
	id = upload(t, srv, token, app, "asset", declared, declared)
	if a := settled(t, srv, token, app, id); a["status"] != "verified" {
		t.Fatalf("retried artifact = %v, want verified", a)
	}
	if !strings.Contains(auditActions(t, uuid.MustParse(org), uuid.Nil), "artifact.reject") {
		t.Error("rejections are not audited")
	}
}

func TestArtifactLimitsAndQuota(t *testing.T) {
	srv := customerServer(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Limits").GetId()
	app := newApp(t, srv, owner, org, slugFor("lim")).GetId()
	token := mintToken(t, srv, owner, org, "apps:read", "artifacts:write")
	path := "/v1/apps/" + app + "/artifacts"
	digest := strings.Repeat("ab", 32)

	for name, body := range map[string]map[string]any{
		"bundle over 64 MiB": {"kind": "hermes_bundle", "sha256": digest, "sizeBytes": artifacts.MaxBundleBytes + 1},
		"asset over 16 MiB":  {"kind": "asset", "sha256": digest, "sizeBytes": artifacts.MaxAssetBytes + 1},
		"unknown kind":       {"kind": "apk", "sha256": digest, "sizeBytes": 10},
		"bad digest":         {"kind": "asset", "sha256": "ABC", "sizeBytes": 10},
		"empty file":         {"kind": "asset", "sha256": digest, "sizeBytes": 0},
		"unknown field":      {"kind": "asset", "sha256": digest, "sizeBytes": 10, "url": "http://evil.example"},
	} {
		if code, _ := rest(t, srv, "POST", path, token, body); code != 400 {
			t.Errorf("%s: code = %d, want 400", name, code)
		}
	}

	// The storage refuses a PUT whose length differs from the declared size.
	data := []byte("exact length")
	_, in := intent(t, srv, token, app, "asset", data)
	up := in["upload"].(map[string]any)
	if code := put(t, up, append(data, '!')); code != 403 {
		t.Errorf("longer PUT = %d, want 403", code)
	}
	if code := put(t, up, data[:5]); code != 403 {
		t.Errorf("shorter PUT = %d, want 403", code)
	}

	// Quota: fill the organization with open uploads, then one more is refused.
	owners := pool(t, ownerURL)
	orgID, appID := uuid.MustParse(org), uuid.MustParse(app)
	if err := execInTenant(owners, orgID, `INSERT INTO artifacts (org_id, app_id, kind, sha256, size_bytes, upload_expires_at, created_by_type, created_by)
		SELECT $1, $2, 'hermes_bundle', lpad(to_hex(i), 64, '0'), $3, now() + interval '10 minutes', 'identity', gen_random_uuid()
		FROM generate_series(1, 80) AS i`, orgID, appID, artifacts.MaxBundleBytes); err != nil {
		t.Fatal(err)
	}
	if code, body := intent(t, srv, token, app, "asset", []byte("one more byte")); code != 409 || body["type"] == nil || !strings.Contains(body["detail"].(string), "limited to") {
		t.Fatalf("over byte quota = %d %v, want 409 quota_exceeded", code, body)
	}
	if err := execInTenant(owners, orgID, `INSERT INTO artifacts (org_id, app_id, kind, sha256, size_bytes, upload_expires_at, created_by_type, created_by)
		SELECT $1, $2, 'asset', lpad(to_hex(i), 64, 'f'), 1, now() + interval '10 minutes', 'identity', gen_random_uuid()
		FROM generate_series(1, 120) AS i`, orgID, appID); err != nil {
		t.Fatal(err)
	}
	if code, body := intent(t, srv, token, app, "asset", []byte("x")); code != 409 || !strings.Contains(body["detail"].(string), "open at once") {
		t.Fatalf("over open-upload quota = %d %v, want 409", code, body)
	}
}

func TestArtifactExpiry(t *testing.T) {
	srv := customerServer(t)
	w := startWorker(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Expiry").GetId()
	app := newApp(t, srv, owner, org, slugFor("exp")).GetId()
	token := mintToken(t, srv, owner, org, "apps:read", "artifacts:write")
	orgID := uuid.MustParse(org)

	data := []byte("late upload")
	_, in := intent(t, srv, token, app, "asset", data)
	id := in["artifact"].(map[string]any)["id"].(string)
	if code := put(t, in["upload"].(map[string]any), data); code != 200 {
		t.Fatalf("PUT = %d", code)
	}
	if err := execInTenant(pool(t, ownerURL), orgID, "UPDATE artifacts SET upload_expires_at = now() - interval '1 second' WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
	if code, body := rest(t, srv, "POST", "/v1/apps/"+app+"/artifacts/"+id+"/complete", token, nil); code != 409 || !strings.Contains(body["detail"].(string), "expired") {
		t.Fatalf("complete after expiry = %d %v, want 409 expired", code, body)
	}

	// The scheduled expiry job (run now instead of in 16 minutes) closes the intent and removes the staged bytes.
	if _, err := w.Insert(context.Background(), artifacts.ExpireArgs{OrgID: orgID, ArtifactID: uuid.MustParse(id)}, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, srv, token, app, id, func(status string) bool { return status == "expired" })
	if _, err := testStore(t, "pp-worker").ReadStaged(context.Background(), artifacts.StagingKey(orgID, uuid.MustParse(id)), &bytes.Buffer{}, 100); err == nil {
		t.Fatal("staged bytes of an expired intent were kept")
	}

	// A new intent for the same content starts over and can complete.
	id2 := upload(t, srv, token, app, "asset", data, data)
	if id2 != id {
		t.Fatalf("new intent made artifact %s, want the same row %s", id2, id)
	}
	if a := settled(t, srv, token, app, id); a["status"] != "verified" {
		t.Fatalf("artifact = %v, want verified", a)
	}
}

func TestArtifactTenantIsolationAndScopes(t *testing.T) {
	srv := customerServer(t)
	ownerA, ownerB := newCustomer(t, "owner-a"), newCustomer(t, "owner-b")
	orgA := newOrgFor(t, orgClient(srv, ownerA), "Tenant A").GetId()
	orgB := newOrgFor(t, orgClient(srv, ownerB), "Tenant B").GetId()
	appA := newApp(t, srv, ownerA, orgA, slugFor("ta")).GetId()
	tokenA := mintToken(t, srv, ownerA, orgA, "apps:read", "artifacts:write")
	tokenB := mintToken(t, srv, ownerB, orgB, "apps:read", "artifacts:write")
	readOnlyA := mintToken(t, srv, ownerA, orgA, "apps:read")

	data := []byte("tenant a asset")
	_, in := intent(t, srv, tokenA, appA, "asset", data)
	id := in["artifact"].(map[string]any)["id"].(string)
	base := "/v1/apps/" + appA + "/artifacts"

	for name, call := range map[string]func() int{
		"intent":   func() int { c, _ := intent(t, srv, tokenB, appA, "asset", data); return c },
		"get":      func() int { c, _ := rest(t, srv, "GET", base+"/"+id, tokenB, nil); return c },
		"complete": func() int { c, _ := rest(t, srv, "POST", base+"/"+id+"/complete", tokenB, nil); return c },
	} {
		if code := call(); code != 404 {
			t.Errorf("org B %s on org A's artifact = %d, want 404", name, code)
		}
	}
	if code, _ := intent(t, srv, readOnlyA, appA, "asset", data); code != 403 {
		t.Errorf("intent without artifacts:write = %d, want 403", code)
	}
	if code, _ := rest(t, srv, "POST", base+"/"+id+"/complete", readOnlyA, nil); code != 403 {
		t.Errorf("complete without artifacts:write = %d, want 403", code)
	}
	if code, _ := rest(t, srv, "GET", base+"/"+id, readOnlyA, nil); code != 200 {
		t.Errorf("get with apps:read = %d, want 200", code)
	}
	if !strings.Contains(auditOutcomes(t, uuid.MustParse(orgA), "artifact.intent"), "denied") {
		t.Error("the refused intent is not audited")
	}

	// Same bytes in another organization are its own artifact.
	appB := newApp(t, srv, ownerB, orgB, slugFor("tb")).GetId()
	if code, inB := intent(t, srv, tokenB, appB, "asset", data); code != 200 || inB["upload"] == nil || inB["artifact"].(map[string]any)["id"] == id {
		t.Fatalf("org B intent for the same bytes = %d %v, want its own artifact and upload", code, inB)
	}
}

func TestArtifactDatabaseAndStorageGuards(t *testing.T) {
	srv := customerServer(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Guards").GetId()
	app := newApp(t, srv, owner, org, slugFor("grd")).GetId()
	token := mintToken(t, srv, owner, org, "apps:read", "artifacts:write")
	orgID := uuid.MustParse(org)
	_, in := intent(t, srv, token, app, "asset", []byte("guarded"))
	id := in["artifact"].(map[string]any)["id"].(string)

	// The customer API role cannot decide verification. It may write status and
	// reject_reason (column grants), so only the trigger stops this.
	err := execInTenant(pool(t, customerURL), orgID, "UPDATE artifacts SET status = 'rejected', reject_reason = 'x' WHERE id = $1", id)
	if sqlState(err) != insufficientPrivilege {
		t.Fatalf("customer role deciding verification: %v, want 42501", err)
	}
	// The worker role sees nothing without the tenant context.
	var n int
	if err := pool(t, workerURL).QueryRow(context.Background(), "SELECT count(*) FROM artifacts").Scan(&n); err != nil || n != 0 {
		t.Fatalf("worker without tenant context sees %d rows (%v)", n, err)
	}
	// A verified row never changes, whoever asks.
	workers := pool(t, workerURL)
	if err := execInTenant(workers, orgID, "UPDATE artifacts SET status = 'verifying' WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
	if err := execInTenant(workers, orgID, "UPDATE artifacts SET status = 'verified', verified_at = now(), media_type = 'text/plain' WHERE id = $1", id); err != nil {
		t.Fatal(err)
	}
	// This change satisfies every CHECK constraint, so only the trigger stops it.
	err = execInTenant(workers, orgID, "UPDATE artifacts SET media_type = 'image/png' WHERE id = $1", id)
	if sqlState(err) != "23514" {
		t.Fatalf("changing a verified row: %v, want 23514", err)
	}
	// Nobody but the owner can delete artifact rows.
	if err := execInTenant(workers, orgID, "DELETE FROM artifacts WHERE id = $1", id); sqlState(err) != insufficientPrivilege {
		t.Fatalf("worker delete: %v, want 42501", err)
	}

	// Storage credentials: customer-api can only write to staging.
	customerS3 := testStore(t, "pp-customer-api")
	if _, err := customerS3.ReadStaged(context.Background(), artifacts.StagingKey(orgID, uuid.MustParse(id)), &bytes.Buffer{}, 10); err == nil {
		t.Error("customer credential read a staged object")
	}
	if _, err := customerS3.PutVerified(context.Background(), artifacts.VerifiedKey(orgID, strings.Repeat("0", 64)), bytes.NewReader([]byte("x")), 1); err == nil {
		t.Error("customer credential wrote to the verified bucket")
	}
}

func auditActions(t *testing.T, org, target uuid.UUID) string {
	t.Helper()
	var out string
	err := db.InTenantTx(context.Background(), pool(t, ownerURL), org, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT coalesce(string_agg(action, ','), '') FROM audit_events
			WHERE org_id = $1 AND ($2 = '00000000-0000-0000-0000-000000000000'::uuid OR target_id = $2)`, org, target).Scan(&out)
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func auditOutcomes(t *testing.T, org uuid.UUID, action string) string {
	t.Helper()
	var out string
	err := db.InTenantTx(context.Background(), pool(t, ownerURL), org, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT coalesce(string_agg(outcome, ','), '') FROM audit_events WHERE org_id = $1 AND action = $2`, org, action).Scan(&out)
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
