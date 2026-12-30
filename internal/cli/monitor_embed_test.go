package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestMonitorEmbedWritesTheFileTheSDKsRead(t *testing.T) {
	api := newStubAPI(t, map[string]stubReply{
		"GET /v1/token": {200, `{"organizationId":"` + orgID + `","tokenId":"` + uuid.NewString() + `","scopes":["apps:read"]}`},
	})
	e := loggedIn(t, api)
	_ = saveProject(e.WorkDir, projectConfig{AppID: uuid.MustParse(appID), AppSlug: "shop"})

	if code := run(t, e, "monitor", "embed", "--platform", "android", "--ingest-url", "https://ingest.example.com", "--allow-taps"); code != 0 {
		t.Fatalf("monitor embed: exit %d, %s", code, e.errOut)
	}
	b, err := os.ReadFile(filepath.Join(e.WorkDir, "patchpilot", "android", "PatchPilotMonitor.embedded.json"))
	if err != nil {
		t.Fatal(err)
	}
	// Exactly the members the Kotlin and Swift cores require; they refuse any other.
	want := `{
  "format": 1,
  "ingestUrl": "https://ingest.example.com",
  "organizationId": "` + orgID + `",
  "appId": "` + appID + `",
  "platform": "android",
  "channel": "production",
  "capture": {
    "screenshot": false,
    "video": false,
    "taps": true
  }
}
`
	if string(b) != want {
		t.Fatalf("embedded file\n%s\nwant\n%s", b, want)
	}

	for _, c := range []struct {
		args []string
		err  string
	}{
		{[]string{"--platform", "ios", "--ingest-url", "http://10.0.2.2:8084"}, "https"},
		{[]string{"--platform", "ios", "--ingest-url", "https://u@ingest.example.com"}, "bare https origin"},
		{[]string{"--platform", "web", "--ingest-url", "https://ingest.example.com"}, "android or ios"},
		{[]string{"--platform", "ios", "--ingest-url", "https://ingest.example.com", "--channel", "Prod"}, "channel"},
	} {
		if code := run(t, e, append([]string{"monitor", "embed"}, c.args...)...); code != 1 || !strings.Contains(e.errOut.String(), c.err) {
			t.Fatalf("%v: exit %d, %s", c.args, code, e.errOut)
		}
	}
	if code := run(t, e, "monitor", "embed", "--platform", "ios", "--ingest-url", "http://127.0.0.1:8084"); code != 0 {
		t.Fatalf("loopback http: exit %d, %s", code, e.errOut)
	}
	if code := run(t, e, "monitor"); code != 2 {
		t.Fatalf("bare monitor: exit %d", code)
	}
}
