//go:build integration

package integration

import (
	"context"
	"fmt"
	"strings"
	"testing"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// TestDataScreens covers P13 B2 (ADR-0035): the worker keeps screen documents when it verifies them, a draft
// refuses a ui/<id>.json screen a device would refuse, and GetRevision returns each screen's resolved form.
func TestDataScreens(t *testing.T) {
	srv := customerServer(t)
	startWorker(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Screens").GetId()
	s := dataApp(t, srv, owner, org, newTrust(t))

	verified := func(name, contentType, body string) string {
		t.Helper()
		a := dataResource(t, srv, s, name, contentType, []byte(body))
		if a["status"] != "verified" {
			t.Fatalf("%s = %v", name, a)
		}
		return a["id"].(string)
	}
	screen := func(id, value string) string {
		return fmt.Sprintf(`{"ui":1,"screen":%q,"catalog":1,"root":{"type":"column","children":[`+
			`{"type":"text","props":{"value":%s}},{"type":"image","props":{"src":"img/logo.png","alt":"Logo"}}]}}`, id, value)
	}
	logo := verified("logo.png", "image/png", "\x89PNG\r\n\x1a\n"+strings.Repeat("p", 64))
	home := verified("home.json", "application/json", screen("home", `{"$config":"banner.text"}`))
	badBinding := verified("bad.json", "application/json", screen("bad", `{"$config":"maxItems"}`))
	plain := verified("copy.json", "application/json", `{"copy":"hello"}`)
	res := func(path, id string) map[string]any { return map[string]any{"path": path, "artifactId": id} }
	draft := func(refs ...any) (int, map[string]any) {
		return draftData(t, srv, s, `{"banner.text":"Spring sale"}`, map[string]any{"resources": refs})
	}

	for name, c := range map[string]struct {
		refs []any
		want string
	}{
		"a binding to an int":        {[]any{res("img/logo.png", logo), res("ui/bad.json", badBinding)}, "ui/bad.json: binding"},
		"a screen under another id":  {[]any{res("img/logo.png", logo), res("ui/other.json", home)}, "ui/other.json: parse"},
		"JSON that is not a screen":  {[]any{res("ui/copy.json", plain)}, "ui/copy.json: parse"},
		"a screen without its image": {[]any{res("ui/home.json", home)}, "ui/home.json: path"},
	} {
		if code, b := draft(c.refs...); code != 400 || !strings.Contains(fmt.Sprint(b["detail"]), c.want) {
			t.Errorf("draft with %s = %d %v, want 400 %q", name, code, b, c.want)
		}
	}
	// The ui/ folder is what makes a file a screen; the same document elsewhere is an ordinary resource.
	if code, b := draft(res("data/bad.json", badBinding)); code != 201 {
		t.Fatalf("a screen document outside ui/ = %d %v", code, b)
	}
	code, d := draft(res("img/logo.png", logo), res("ui/home.json", home))
	if code != 201 {
		t.Fatalf("draft with a screen = %d %v", code, d)
	}
	got, err := dataClient(srv, owner).GetRevision(context.Background(), req(&customerv1.GetRevisionRequest{OrganizationId: org, AppId: s.app,
		Number: int32(d["number"].(float64))}))
	if err != nil {
		t.Fatal(err)
	}
	screens := got.Msg.GetData().GetScreens()
	want := `{"ui":1,"screen":"home","catalog":1,"root":{"type":"column","props":{"gap":0,"padding":0,"align":"start"},"children":[` +
		`{"type":"text","props":{"value":"Spring sale","style":"body","tone":"default"}},` +
		`{"type":"image","props":{"file":"img/logo.png","alt":"Logo"}}]}}`
	if len(screens) != 1 || screens[0].GetPath() != "ui/home.json" || screens[0].GetFailure() != "" || screens[0].GetResolvedJson() != want {
		t.Fatalf("screens = %v", screens)
	}
}
