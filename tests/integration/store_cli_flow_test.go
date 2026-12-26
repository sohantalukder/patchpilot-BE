//go:build integration

package integration

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/cli"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/storeapi/appstore"
	"github.com/sohantalukder/patchpilot/internal/storeapi/play"
	"github.com/sohantalukder/patchpilot/internal/storeapi/storetest"
)

// TestStoreWholeFlowThroughTheCLI runs the store commands of the real CLI
// against the customer API and the fake stores. Every production step asks
// first, a second member approves it with step-up through the console RPC,
// and the CLI runs it with --request: Android upload, promote at 10%, 50%,
// pause, resume, complete; iOS upload to a TestFlight group, a phased
// submission, then pause, resume and complete.
func TestStoreWholeFlowThroughTheCLI(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	stores := newFakeStores(t)
	owner, approver := newCustomer(t, "owner"), newCustomer(t, "approver")
	org := newOrgFor(t, orgClient(srv, owner), "Store CLI flow").GetId()
	join(t, srv, owner, org, approver, customerv1.Role_ROLE_APPROVER)
	app, storeID := storeApp(t, srv, owner, org, customerv1.Framework_FRAMEWORK_FLUTTER)
	stores.play.AddApp(storeID)
	group := stores.appStore.AddBetaGroup(stores.appStore.AddApp(storeID), "Team")
	token := mintToken(t, srv, owner, org, "apps:read", "store:read", "store:write")

	dir := t.TempDir()
	write := func(name string, b []byte) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write("patchpilot.json", []byte(fmt.Sprintf(`{"appId":%q,"appSlug":%q}`, app.GetId(), app.GetSlug())))
	vars := map[string]string{"PATCHPILOT_API_URL": srv.URL, "PATCHPILOT_TOKEN": token,
		"PATCHPILOT_PLAY_KEY_FILE": write("sa.json", storetest.ServiceAccountJSON(t)),
		"PATCHPILOT_ASC_KEY_FILE":  write("AuthKey.p8", stores.appStore.P8),
		"PATCHPILOT_ASC_KEY_ID":    stores.appStore.KeyID, "PATCHPILOT_ASC_ISSUER_ID": stores.appStore.IssuerID}
	var all strings.Builder
	pp := func(want int, args ...string) string {
		t.Helper()
		var out, errOut bytes.Buffer
		env := cli.Env{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut, HTTP: http.DefaultClient,
			ConfigDir: filepath.Join(dir, "config"), WorkDir: dir, Getenv: func(k string) string { return vars[k] },
			Stores: cli.StoreOptions{
				Play:     []play.Option{play.WithTestServer(stores.play.URL, stores.play.Client)},
				AppStore: []appstore.Option{appstore.WithTestServer(stores.appStore.URL, stores.appStore.Client)},
			}}
		if code := cli.Run(ctx, args, env); code != want {
			t.Fatalf("patchpilot %s: exit %d, want %d\n%s%s", strings.Join(args, " "), code, want, out.String(), errOut.String())
		}
		all.WriteString(out.String() + errOut.String())
		return out.String()
	}
	// approved runs a production step: it stops for approval, the approver
	// decides through the console, and the same command runs with --request.
	approvals := 0
	approved := func(args ...string) {
		t.Helper()
		out := pp(3, args...)
		m := regexp.MustCompile(`Request (\S+) \(digest ([0-9a-f]{64})\)`).FindStringSubmatch(out)
		if m == nil {
			t.Fatalf("no request in:\n%s", out)
		}
		if _, err := storeClient(srv, approver).DecideStoreAction(ctx, req(&customerv1.DecideStoreActionRequest{OrganizationId: org,
			AppId: app.GetId(), ActionId: m[1], ApprovalDigest: m[2], Approve: true})); err != nil {
			t.Fatalf("approve %v: %v", args, err)
		}
		pp(0, append(args, "--request", m[1])...)
		approvals++
	}
	release := func(track, build string) *customerv1.StoreRelease {
		t.Helper()
		r := findRelease(storeReleases(t, srv, owner, org, app.GetId()), track, build)
		if r == nil {
			t.Fatalf("no %s release of build %s", track, build)
		}
		return r
	}

	// Android.
	pp(0, "store", "upload", "--platform", "android", "--file", write("app.aab", []byte("android bundle")), "--track", "internal", "--version", "1.2.0")
	if r := release("internal", "100"); r.GetStatus() != "completed" || r.GetVersion() != "1.2.0" || r.GetSource() != "cli" {
		t.Fatalf("internal release = %v", r)
	}
	approved("store", "promote", "--platform", "android", "--to", "production", "--version-code", "100", "--rollout", "10", "--priority", "3")
	if r := release("production", "100"); r.GetStatus() != "in_progress" || r.GetRolloutFraction() != 0.1 || r.GetInAppUpdatePriority() != 3 || r.GetVersion() != "1.2.0" {
		t.Fatalf("production after promote = %v", r)
	}
	approved("store", "rollout", "--platform", "android", "--percent", "50")
	approved("store", "rollout", "--platform", "android", "--pause")
	if r := release("production", "100"); r.GetStatus() != "halted" || r.GetRolloutFraction() != 0.5 {
		t.Fatalf("production after pause = %v", r)
	}
	approved("store", "rollout", "--platform", "android", "--resume")
	approved("store", "rollout", "--platform", "android", "--complete")
	if r := release("production", "100"); r.GetStatus() != "completed" || r.GetRolloutFraction() != 0 {
		t.Fatalf("production after complete = %v", r)
	}
	if rs := stores.play.Releases(storeID, "production"); len(rs) != 1 || rs[0].Status != "completed" {
		t.Fatalf("Play production = %+v", rs)
	}

	// iOS.
	pp(0, "store", "upload", "--platform", "ios", "--file", write("app.ipa", bytes.Repeat([]byte("ipa"), 50_000)), "--version", "2.0.0", "--build", "45", "--testflight-group", "Team")
	if len(stores.appStore.BetaGroupBuilds(group)) != 1 || release("testflight", "45").GetStatus() != "ready" {
		t.Fatal("the build is not in TestFlight")
	}
	approved("store", "submit", "--platform", "ios", "--version", "2.0.0", "--build", "45", "--phased")
	if r := release("app_store", "45"); r.GetStatus() != "submitted" || r.GetPhasedState() != "inactive" || r.GetReviewState() != "WAITING_FOR_REVIEW" {
		t.Fatalf("app_store after submit = %v", r)
	}
	version := stores.appStore.Submissions()[0].Versions[0]
	for _, step := range []struct{ flag, phased, status string }{{"--pause", "paused", "halted"}, {"--resume", "active", "in_progress"}, {"--complete", "complete", "completed"}} {
		approved("store", "rollout", "--platform", "ios", "--version", "2.0.0", step.flag)
		if r := release("app_store", "45"); r.GetPhasedState() != step.phased || r.GetStatus() != step.status {
			t.Fatalf("app_store after %s = %v", step.flag, r)
		}
	}
	if p := stores.appStore.Phased(version); p.State != "COMPLETE" {
		t.Fatalf("Apple phased release = %+v", p)
	}
	if out := pp(0, "store", "status"); !strings.Contains(out, "Live from Google Play") || !strings.Contains(out, "Live from App Store Connect") {
		t.Fatalf("status:\n%s", out)
	}

	for action, want := range map[string]int{"store_action.request": approvals, "store_action.approve": approvals, "store_action.claim": approvals,
		"store_action.finish": approvals, "store_release.upload": 2, "store_release.promote": 1, "store_release.rollout": 3,
		"store_release.halt": 2, "store_release.complete": 2, "store_release.submit": 1} {
		if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = $1 AND outcome = 'success'", action); n != want {
			t.Errorf("%s audited %d times, want %d", action, n, want)
		}
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM store_actions WHERE state = 'succeeded' AND runner = 'cli'"); n != approvals {
		t.Errorf("%d succeeded CLI actions, want %d", n, approvals)
	}
	if strings.Contains(all.String(), "PRIVATE KEY") {
		t.Fatal("a store key reached the CLI output")
	}
}
