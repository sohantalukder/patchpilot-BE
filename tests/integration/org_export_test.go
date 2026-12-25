//go:build integration

package integration

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
)

func exportClient(srv *httptest.Server, p person) customerv1connect.ExportsClient {
	return customerv1connect.NewExportsClient(srv.Client(), srv.URL, connect.WithProtoJSON(),
		connect.WithInterceptors(withHeaders(customerOrigin, customerAccount.cookie+"="+p.Token)))
}

// TestOrganizationExport checks ADR-0025: owners and admins with a recent
// sign-in get a zip of their organization's data and nothing of another
// organization's; data schemas and revisions (with the exact manifest
// text) are in it, no token hash or signed envelope is; one export runs at
// a time and one per cooldown; it is audited, and its body never
// reaches the request log.
func TestOrganizationExport(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	owner, admin, dev, outsider := newCustomer(t, "owner"), newCustomer(t, "admin"), newCustomer(t, "dev"), newCustomer(t, "outsider")
	org := newOrgFor(t, orgClient(srv, owner), "Export me").GetId()
	join(t, srv, owner, org, admin, customerv1.Role_ROLE_ADMIN)
	join(t, srv, owner, org, dev, customerv1.Role_ROLE_DEVELOPER)
	// A root and a release, not a signed update: waiting on the artifact worker would add nothing the export reads.
	app := newApp(t, srv, owner, org, slugFor("export")).GetId()
	token := mintToken(t, srv, owner, org, "apps:read", "releases:write", "roots:write")
	pushFirstRoot(t, srv, token, app, newTrust(t))
	registerRuntime(t, srv, token, app)
	// Data: schema home@1, one signed revision and one draft.
	ds := dataApp(t, srv, owner, org, newTrust(t))
	_, signedPayload := signedData(t, srv, ds, `{"theme":"dark"}`, nil)
	if code, d := draftData(t, srv, ds, `{"banner.text":"Draft only"}`, nil); code != 201 {
		t.Fatalf("draft = %d %v", code, d)
	}
	other := newOrgFor(t, orgClient(srv, outsider), "Not mine").GetId()
	otherApp := newApp(t, srv, outsider, other, slugFor("hidden"))

	export := func(p person, org string) (*connect.Response[customerv1.ExportOrganizationResponse], error) {
		return exportClient(srv, p).ExportOrganization(ctx, req(&customerv1.ExportOrganizationRequest{OrganizationId: org}))
	}
	_, err := export(dev, org)
	wantCode(t, "developer", err, connect.CodePermissionDenied)
	_, err = export(outsider, org)
	wantCode(t, "another organization's owner", err, connect.CodeNotFound)
	_, err = export(staleCustomerSession(t, owner), org)
	wantCode(t, "owner with an old sign-in", err, connect.CodeFailedPrecondition)

	conn, err := pool(t, ownerURL).Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock(hashtextextended('export:' || $1::uuid::text, 0))", org); err != nil {
		t.Fatal(err)
	}
	_, err = export(admin, org)
	wantCode(t, "while another export runs", err, connect.CodeAborted)
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_unlock_all()"); err != nil {
		t.Fatal(err)
	}
	conn.Release()

	res, err := export(admin, org)
	if err != nil {
		t.Fatalf("admin export: %v", err)
	}
	d := res.Msg.GetData()
	if !strings.HasPrefix(d.GetFileName(), "patchpilot-export-") || !strings.HasSuffix(d.GetFileName(), ".zip") {
		t.Fatalf("file name = %q", d.GetFileName())
	}
	zr, err := zip.NewReader(bytes.NewReader(d.GetArchive()), int64(len(d.GetArchive())))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		_ = rc.Close()
		if !json.Valid(b) {
			t.Fatalf("%s is not JSON", f.Name)
		}
		files[f.Name] = string(b)
	}
	for _, name := range []string{"manifest.json", "organization.json", "members.json", "apps.json", "releases.json", "updates.json", "data-schemas.json", "data-revisions.json", "deployments.json", "audit-events.json", "api-tokens.json", "billing.json"} {
		if _, ok := files[name]; !ok {
			t.Fatalf("missing %s; have %v", name, len(files))
		}
	}
	checks := map[string][]string{
		"organization.json": {"Export me"},
		"members.json":      {dev.Email, `"role": "developer"`},
		"apps.json":         {app, `"approvalRequired": true`, `"version": 1`, `"payloadSha256"`},
		"releases.json":     {`"version": "1.0.0"`, `"runtimeFingerprint": "rn1-`},
		"audit-events.json": {`"organization.create"`, "root.upload"},
		"api-tokens.json":   {`"prefix": "ppat_`},
		"data-schemas.json": {ds.app, `"name": "home"`, `"maxLength": 40`},
		"data-revisions.json": {`"status": "signed"`, `"status": "draft"`, `"signerKeyIds": [`, `"rootVersion": 1`,
			`"payloadSha256": "` + sha256Hex(signedPayload) + `"`, "Draft only"},
	}
	for name, parts := range checks {
		if !containsAll(files[name], parts...) {
			t.Fatalf("%s lacks %v:\n%s", name, parts, files[name])
		}
	}
	all := strings.Join(func() []string {
		var out []string
		for _, b := range files {
			out = append(out, b)
		}
		return out
	}(), "\n")
	var revisions []struct{ Status, Payload string }
	if err := json.Unmarshal([]byte(files["data-revisions.json"]), &revisions); err != nil || len(revisions) != 2 {
		t.Fatalf("data revisions = %v %v", revisions, err)
	}
	if revisions[0].Status != "signed" || revisions[0].Payload != string(signedPayload) {
		t.Fatalf("the signed revision's payload is not the exact signed bytes:\n%s", revisions[0].Payload)
	}
	for _, leak := range []string{otherApp.GetId(), "Not mine", outsider.Email, "token_hash", "tokenHash", "envelope", "rolloutSeed", "approvalRequest", token} {
		if strings.Contains(all, leak) {
			t.Fatalf("the export contains %q", leak)
		}
	}

	_, err = export(owner, org)
	wantCode(t, "a second export within the cooldown", err, connect.CodeAborted)
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'organization.export' AND outcome = 'success' AND actor_id = $1", admin.ID); n != 1 {
		t.Fatalf("export audit events = %d, want 1", n)
	}
	var respBody string
	var respBytes int64
	waitRow(t, "SELECT response_body, response_bytes FROM ops.request_logs WHERE request_id = $1", []any{res.Header().Get("X-Request-Id")}, &respBody, &respBytes)
	if respBody != "" || respBytes == 0 {
		t.Fatalf("request log kept %d body characters (%d bytes sent), want none and a size", len(respBody), respBytes)
	}
}
