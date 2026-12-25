//go:build integration

package integration

import (
	"fmt"
	"strings"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/signing"
)

// TestDataResourcesAreCheckedBeforeUse covers ADR-0028 §4: only allowed,
// non-executable types are accepted, the worker checks the bytes against the
// declared type, and a revision only places verified data resources.
func TestDataResourcesAreCheckedBeforeUse(t *testing.T) {
	srv := customerServer(t)
	startWorker(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Data resources").GetId()
	s := dataApp(t, srv, owner, org, newTrust(t))
	intentFor := func(fileName, contentType string, data []byte) (int, map[string]any) {
		return rest(t, srv, "POST", "/v1/apps/"+s.app+"/data/resources", s.token,
			map[string]any{"fileName": fileName, "contentType": contentType, "sha256": sha256Hex(data), "sizeBytes": len(data)})
	}
	if code, b := intentFor("app.js", "application/javascript", []byte("alert(1)")); code != 400 {
		t.Fatalf("javascript resource = %d %v", code, b)
	}
	if code, b := intentFor("payload.dex", "text/plain", []byte("dex\n035")); code != 400 || !strings.Contains(fmt.Sprint(b["detail"]), "executable") {
		t.Fatalf("executable extension = %d %v", code, b)
	}
	if code, b := intentFor("big.json", "application/json", make([]byte, 10<<20+1)); code != 400 {
		t.Fatalf("resource over 10 MiB = %d %v", code, b)
	}

	png := []byte("\x89PNG\r\n\x1a\n" + strings.Repeat("p", 64))
	logo := dataResource(t, srv, s, "logo.png", "image/png", png)
	if logo["status"] != "verified" || logo["contentType"] != "image/png" || logo["kind"] != "data_resource" {
		t.Fatalf("PNG resource = %v", logo)
	}
	fake := dataResource(t, srv, s, "photo.jpg", "image/jpeg", []byte("this is not a jpeg at all"))
	if fake["status"] != "rejected" || !strings.Contains(fmt.Sprint(fake["rejectReason"]), "not image/jpeg") {
		t.Fatalf("text declared as JPEG = %v", fake)
	}
	script := dataResource(t, srv, s, "icon.svg", "image/svg+xml", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`))
	if script["status"] != "rejected" {
		t.Fatalf("SVG with a script = %v", script)
	}
	handler := dataResource(t, srv, s, "badge.svg", "image/svg+xml", []byte(`<svg xmlns="http://www.w3.org/2000/svg"><rect onclick="alert(1)"/></svg>`))
	if handler["status"] != "rejected" {
		t.Fatalf("SVG with an event handler = %v", handler)
	}
	copyText := []byte(`{"copy":"hello"}`)
	copyRes := dataResource(t, srv, s, "strings.json", "application/json", copyText)
	if copyRes["status"] != "verified" {
		t.Fatalf("JSON resource = %v", copyRes)
	}
	if code, b := intentFor("again.txt", "text/plain", copyText); code != 409 {
		t.Fatalf("same bytes as another type = %d %v", code, b)
	}
	if code, b := rest(t, srv, "POST", "/v1/apps/"+s.app+"/artifacts/"+logo["id"].(string)+"/complete", s.token, nil); code != 403 && code != 404 {
		t.Fatalf("completing a data resource as an update artifact = %d %v", code, b)
	}

	res := func(path, id string) map[string]any { return map[string]any{"path": path, "artifactId": id} }
	for name, refs := range map[string][]any{
		"a rejected resource":       {res("photo.jpg", fake["id"].(string))},
		"an executable path":        {res("logo.js", logo["id"].(string))},
		"paths equal ignoring case": {res("a.png", logo["id"].(string)), res("A.png", copyRes["id"].(string))},
	} {
		if code, b := draftData(t, srv, s, `{}`, map[string]any{"resources": refs}); code != 400 {
			t.Errorf("draft with %s = %d %v", name, code, b)
		}
	}
	code, d := draftData(t, srv, s, `{}`, map[string]any{"resources": []any{res("img/logo.png", logo["id"].(string)), res("copy/strings.json", copyRes["id"].(string))}})
	if code != 201 {
		t.Fatalf("draft with resources = %d %v", code, d)
	}
	m, err := signing.ParseDataManifest(payloadOf(t, d))
	if err != nil || len(m.Resources) != 2 || m.Resources[1].Path != "img/logo.png" || m.Resources[1].SHA256 != sha256Hex(png) || m.Resources[1].ContentType != "image/png" {
		t.Fatalf("manifest resources = %+v, %v", m.Resources, err)
	}
	code, list := rest(t, srv, "GET", "/v1/apps/"+s.app+"/data/resources", s.token, nil)
	if code != 200 || len(list["resources"].([]any)) != 5 {
		t.Fatalf("resource list = %d %v", code, list)
	}
	for action, want := range map[string]int{"data.resource.intent": 5, "data.resource.complete": 5} {
		if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = $1 AND outcome = 'success'", action); n != want {
			t.Errorf("audit %s = %d, want %d", action, n, want)
		}
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'artifact.reject'"); n != 3 {
		t.Errorf("worker rejections audited %d times, want 3", n)
	}
}
