//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"connectrpc.com/connect"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/signing"
)

// TestDataSchemasAndValueValidation covers ADR-0028 §1, §3 and §8: schemas
// are immutable, drafts are checked against their key definitions, and only
// owners, admins and developers (or tokens with data:write) write data.
func TestDataSchemasAndValueValidation(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	owner, dev, qa, releaser := newCustomer(t, "owner"), newCustomer(t, "dev"), newCustomer(t, "qa"), newCustomer(t, "releaser")
	org := newOrgFor(t, orgClient(srv, owner), "Data schemas").GetId()
	join(t, srv, owner, org, dev, customerv1.Role_ROLE_DEVELOPER)
	join(t, srv, owner, org, qa, customerv1.Role_ROLE_QA)
	join(t, srv, owner, org, releaser, customerv1.Role_ROLE_RELEASE_MANAGER)
	s := dataApp(t, srv, owner, org, newTrust(t))

	if code, b := createSchema(t, srv, s, "home", 1, `[]`); code != 409 || !strings.Contains(fmt.Sprint(b["detail"]), "create a new major") {
		t.Fatalf("recreating home@1 = %d %v", code, b)
	}
	for name, keys := range map[string]string{
		"default outside its range": `[{"key":"n","type":"int","default":11,"max":10}]`,
		"unknown type":              `[{"key":"n","type":"float","default":1}]`,
		"enum on a bool":            `[{"key":"b","type":"bool","default":true,"enum":[true]}]`,
	} {
		if code, b := createSchema(t, srv, s, "bad", 1, keys); code != 400 {
			t.Errorf("schema with %s = %d %v", name, code, b)
		}
	}
	if code, b := rest(t, srv, "GET", "/v1/apps/"+s.app+"/data/schemas/home/1", s.token, nil); code != 200 || len(b["keys"].([]any)) != 3 {
		t.Fatalf("get home@1 = %d %v", code, b)
	}
	if _, err := pool(t, customerURL).Exec(ctx, "UPDATE data_schemas SET keys = '[]'"); sqlState(err) != insufficientPrivilege {
		t.Fatalf("customer role updating a schema: %v, want permission denied", err)
	}

	// Values are checked against their keys; missing keys take their defaults.
	for name, values := range map[string]string{
		"wrong type":        `{"maxItems":"5"}`,
		"above the maximum": `{"maxItems":11}`,
		"below the minimum": `{"maxItems":0}`,
		"not in the enum":   `{"theme":"blue"}`,
		"too long":          `{"banner.text":"` + strings.Repeat("x", 41) + `"}`,
		"unknown key":       `{"nope":1}`,
		"repeated key":      `{"theme":"dark","theme":"light"}`,
	} {
		if code, b := draftData(t, srv, s, values, nil); code != 400 {
			t.Errorf("draft with %s = %d %v", name, code, b)
		}
	}
	if code, b := draftData(t, srv, s, `{}`, map[string]any{"flags": json.RawMessage(`[{"key":"x","variants":{},"default":"a","seed":"short","rules":[]}]`)}); code != 400 {
		t.Errorf("draft with an invalid flag = %d %v", code, b)
	}
	if code, b := draftData(t, srv, s, `{}`, map[string]any{"schema": map[string]any{"name": "home", "major": 2}}); code != 400 {
		t.Errorf("draft for a missing schema major = %d %v", code, b)
	}
	code, d := draftData(t, srv, s, `{"maxItems":7,"theme":"dark"}`, map[string]any{"flags": json.RawMessage(testFlags)})
	if code != 201 || d["number"] != float64(1) || d["status"] != "draft" {
		t.Fatalf("draft = %d %v", code, d)
	}
	m, err := signing.ParseDataManifest(payloadOf(t, d))
	if err != nil || string(m.Config["banner.text"].Value) != `"Welcome"` || string(m.Config["maxItems"].Value) != "7" || len(m.Flags) != 1 ||
		m.RevisionID != d["id"] || m.AppID != s.app || m.Schema != (signing.SchemaRef{Name: "home", Major: 1}) {
		t.Fatalf("manifest = %+v, %v", m, err)
	}

	// Who may write: owners, admins and developers; tokens need data:write.
	data := func(p person) error {
		_, err := dataClient(srv, p).CreateRevisionDraft(ctx, req(&customerv1.CreateRevisionDraftRequest{OrganizationId: org, AppId: s.app,
			Platform: customerv1.Platform_PLATFORM_IOS, Schema: &customerv1.DataSchemaRef{Name: "home", Major: 1}, ValuesJson: `{"theme":"dark"}`}))
		return err
	}
	wantCode(t, "QA drafting data", data(qa), connect.CodePermissionDenied)
	wantCode(t, "release manager drafting data", data(releaser), connect.CodePermissionDenied)
	if err := data(dev); err != nil {
		t.Fatalf("developer drafting data: %v", err)
	}
	_, err = dataClient(srv, qa).CreateSchema(ctx, req(&customerv1.CreateSchemaRequest{OrganizationId: org, AppId: s.app,
		Schema: &customerv1.DataSchemaRef{Name: "promo", Major: 1}, KeysJson: `[]`}))
	wantCode(t, "QA creating a schema", err, connect.CodePermissionDenied)
	got, err := dataClient(srv, qa).GetRevision(ctx, req(&customerv1.GetRevisionRequest{OrganizationId: org, AppId: s.app, Number: 1}))
	if err != nil || len(got.Msg.GetData().GetConfig()) != 3 || !strings.Contains(got.Msg.GetData().GetFlagsJson(), "newCheckout") {
		t.Fatalf("QA reading revision 1 = %v, %v", got, err)
	}
	readOnly := mintToken(t, srv, owner, org, "data:read")
	if code, b := rest(t, srv, "POST", "/v1/apps/"+s.app+"/data/revisions", readOnly, map[string]any{"platform": "android", "schema": map[string]any{"name": "home", "major": 1}}); code != 403 {
		t.Fatalf("data:read token drafting = %d %v", code, b)
	}
	if code, b := rest(t, srv, "GET", "/v1/apps/"+s.app+"/data/revisions", readOnly, nil); code != 200 || len(b["revisions"].([]any)) != 2 {
		t.Fatalf("data:read token listing = %d %v", code, b)
	}

	for action, want := range map[string]int{"data.schema.create": 1, "data.revision.create": 2} {
		if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = $1 AND outcome = 'success'", action); n != want {
			t.Errorf("audit %s = %d, want %d", action, n, want)
		}
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action IN ('data.revision.create', 'data.schema.create') AND outcome = 'denied'"); n != 4 {
		t.Errorf("denied data writes audited %d times, want 4", n)
	}
}
