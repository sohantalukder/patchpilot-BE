//go:build integration

package integration

import (
	"fmt"
	"strings"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/signing"
)

// TestDataRevisionSignatureRefusals covers ADR-0028 §3: only a threshold of
// the latest root's content keys over exactly the stored bytes signs a
// revision; every refusal is audited and leaves the draft unsigned.
func TestDataRevisionSignatureRefusals(t *testing.T) {
	srv := customerServer(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Data signing").GetId()
	s := dataApp(t, srv, owner, org, newTrust(t))
	code, d := draftData(t, srv, s, `{"theme":"dark"}`, nil)
	if code != 201 {
		t.Fatalf("draft = %d %v", code, d)
	}
	number, payload := int(d["number"].(float64)), payloadOf(t, d)

	refused := func(what string, code int, b map[string]any, class string) {
		t.Helper()
		if code != 400 || !strings.Contains(fmt.Sprint(b["detail"]), class) {
			t.Errorf("%s = %d %v, want 400 %s", what, code, b, class)
		}
	}
	code, b := signData(t, srv, s, number, payload, s.keys.deploy)
	refused("signed with the deployment key", code, b, "threshold")
	code, b = signData(t, srv, s, number, payload, s.keys.root)
	refused("signed with the root key", code, b, "threshold")
	tampered := []byte(strings.Replace(string(payload), `"dark"`, `"light"`, 1))
	code, b = signData(t, srv, s, number, tampered, s.keys.content)
	refused("signed bytes that are not the draft", code, b, "digest")
	code, b = rest(t, srv, "POST", revisionPath(s, number)+"/signature", s.token, envelope(t, signing.ContentType, payload, s.keys.content))
	refused("signed as an update manifest", code, b, "payload_type")

	// A new root with new keys makes the old content key stale.
	next := newTrust(t)
	next.root = s.keys.root
	rootV2 := envelope(t, signing.RootType, rootPayload(t, s.app, 2, yearFromNow(), next), s.keys.root)
	if code, b := rest(t, srv, "POST", "/v1/apps/"+s.app+"/roots", s.token, rootV2); code != 201 {
		t.Fatalf("push root 2 = %d %v", code, b)
	}
	code, b = signData(t, srv, s, number, payload, s.keys.content)
	refused("signed with a content key the latest root dropped", code, b, "threshold")
	if code, b := rest(t, srv, "GET", revisionPath(s, number), s.token, nil); code != 200 || b["status"] != "draft" {
		t.Fatalf("revision after refusals = %d %v", code, b)
	}
	if code, b := signData(t, srv, s, number, payload, next.content); code != 200 || b["status"] != "signed" || b["rootVersion"] != float64(2) {
		t.Fatalf("signed with the current content key = %d %v", code, b)
	}
	if code, b := signData(t, srv, s, number, payload, next.content); code != 409 {
		t.Fatalf("signing twice = %d %v", code, b)
	}
	if code, b := rest(t, srv, "POST", revisionPath(s, number)+"/signature", s.token, map[string]any{"key": "-----BEGIN PRIVATE KEY-----"}); code != 400 {
		t.Fatalf("sending a private key = %d %v", code, b)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'data.revision.sign' AND outcome = 'failure' AND target_id IS NOT NULL"); n != 5 {
		t.Errorf("refused signatures audited %d times, want 5", n)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'data.revision.sign' AND outcome = 'success'"); n != 1 {
		t.Errorf("signatures audited %d times, want 1", n)
	}
}
