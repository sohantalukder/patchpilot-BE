package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeScreen(t *testing.T, dir, name, body string) string {
	t.Helper()
	path := filepath.Join(dir, "ui", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestUIValidate(t *testing.T) {
	dir := t.TempDir()
	good := writeScreen(t, dir, "home.json", `{"ui":1,"screen":"home","catalog":1,"root":{"type":"text","props":{"value":"Hi"}}}`)
	unknown := writeScreen(t, dir, "promo.json", `{"ui":1,"screen":"promo","catalog":1,"root":{"type":"webview"}}`)
	renamed := writeScreen(t, dir, "cart.json", `{"ui":1,"screen":"home","catalog":1,"root":{"type":"divider"}}`)

	e := newTestEnv(t, "", nil)
	if code := run(t, e, "ui", "validate", good); code != 0 || !strings.Contains(e.out.String(), "home.json: ok") {
		t.Fatalf("good screen: exit %d, %s%s", code, e.out, e.errOut)
	}
	for path, want := range map[string]string{unknown: "component", renamed: "devices look for it as ui/home.json"} {
		e := newTestEnv(t, "", nil)
		if code := run(t, e, "ui", "validate", path); code != 1 || !strings.Contains(e.errOut.String(), want) {
			t.Errorf("%s: exit %d, want %q in %q", filepath.Base(path), code, want, e.errOut)
		}
	}
	if code := run(t, newTestEnv(t, "", nil), "ui", "validate"); code != 2 {
		t.Errorf("no file: exit %d, want 2", code)
	}
}

func TestResourceAddRefusesABadScreenBeforeUploading(t *testing.T) {
	e := newTestEnv(t, "", nil)
	bad := writeScreen(t, t.TempDir(), "home.json", `{"ui":1,"screen":"home","catalog":1,"root":{"type":"button","props":{"label":"Go"}}}`)
	if code := run(t, e, "data", "resource", "add", bad); code != 1 || !strings.Contains(e.errOut.String(), "refusing to upload") {
		t.Fatalf("exit %d: %s", code, e.errOut)
	}
}
