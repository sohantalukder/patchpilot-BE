package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/storeapi/play"
	"github.com/sohantalukder/patchpilot/internal/storeapi/storetest"
)

// playSetup is a logged-in env linked to the app, a fake Play with the app,
// and a service account key file passed with --key.
func playSetup(t *testing.T) (testEnv, *stubAPI, *storetest.Play, string, string) {
	t.Helper()
	fake := storetest.NewPlay(t)
	fake.AddApp(storePkg)
	api := newStubAPI(t, storeRoutes())
	e := loggedIn(t, api)
	e.Stores.Play = []play.Option{play.WithTestServer(fake.URL, fake.Client)}
	_ = saveProject(e.WorkDir, projectConfig{AppID: mustUUID(appID), AppSlug: "shop"})
	keyJSON := storetest.ServiceAccountJSON(t)
	var k struct {
		PrivateKey string `json:"private_key"`
	}
	_ = json.Unmarshal(keyJSON, &k)
	return e, api, fake, writeTemp(t, "sa.json", keyJSON), k.PrivateKey
}

func TestStorePromoteToProductionWaitsForApprovalThenRunsTheRequest(t *testing.T) {
	e, api, fake, key, pem := playSetup(t)
	aab := writeTemp(t, "app.aab", []byte(strings.Repeat("bundle", 1000)))
	if code := run(t, e, "store", "upload", "--platform", "android", "--file", aab, "--track", "internal", "--version", "1.2.0", "--key", key); code != 0 {
		t.Fatalf("upload: exit %d, %s", code, e.errOut)
	}
	if rs := fake.Releases(storePkg, "internal"); len(rs) != 1 || rs[0].VersionCodes[0] != 100 || rs[0].Status != "completed" {
		t.Fatalf("internal track = %+v", rs)
	}
	reports := api.requestsTo("POST " + storeBase + "/releases")
	if len(reports) != 1 || reports[0].Body["event"] != "upload" || reports[0].Body["build"] != "100" || reports[0].Body["version"] != "1.2.0" {
		t.Fatalf("upload report = %+v", reports)
	}

	id := uuid.NewString()
	fields := map[string]any{"platform": "android", "op": "promote", "track": "production", "versionCodes": []int64{100}, "userFraction": 0.1}
	api.setRoute("POST "+storeBase+"/actions/check", stubReply{200, `{"decision":"approval_required","request":` + storeAction(t, id, "awaiting_approval", fields) + `}`})
	promote := []string{"store", "promote", "--platform", "android", "--to", "production", "--version-code", "100", "--rollout", "10", "--key", key}
	if code := run(t, e, promote...); code != 3 || !strings.Contains(e.out.String(), "--request "+id) {
		t.Fatalf("promote: exit %d, %s %s", code, e.out, e.errOut)
	}
	if len(fake.Releases(storePkg, "production")) != 0 {
		t.Fatal("production changed before approval")
	}
	check := api.requestsTo("POST " + storeBase + "/actions/check")[0].Body
	if check["op"] != "promote" || check["track"] != "production" || check["userFraction"] != 0.1 {
		t.Fatalf("check body = %v", check)
	}

	api.setRoute("GET "+storeBase+"/actions/"+id, stubReply{200, storeAction(t, id, "approved", fields)})
	api.setRoute("POST "+storeBase+"/actions/"+id+"/claim", stubReply{200, storeAction(t, id, "executing", fields)})
	api.setRoute("POST "+storeBase+"/actions/"+id+"/finish", stubReply{200, storeAction(t, id, "succeeded", fields)})
	if code := run(t, e, append(promote, "--request", id)...); code != 0 {
		t.Fatalf("promote --request: exit %d, %s", code, e.errOut)
	}
	if rs := fake.Releases(storePkg, "production"); len(rs) != 1 || rs[0].Status != "inProgress" || rs[0].UserFraction != 0.1 {
		t.Fatalf("production track = %+v", rs)
	}
	if fin := api.requestsTo("POST " + storeBase + "/actions/" + id + "/finish"); len(fin) != 1 || fin[0].Body["outcome"] != "succeeded" {
		t.Fatalf("finish = %+v", fin)
	}
	reports = api.requestsTo("POST " + storeBase + "/releases")
	if last := reports[len(reports)-1].Body; last["event"] != "promote" || last["status"] != "in_progress" || last["rolloutFraction"] != 0.1 {
		t.Fatalf("promote report = %v", last)
	}
	noKeyLeaked(t, e, api, pem)
}

func TestStoreRolloutReadsTheStagedReleaseFromPlay(t *testing.T) {
	e, api, fake, key, _ := playSetup(t)
	api.setRoute("POST "+storeBase+"/actions/check", stubReply{200, allowed})
	aab := writeTemp(t, "app.aab", []byte("bundle"))
	steps := [][]string{
		{"upload", "--file", aab, "--track", "beta"},
		{"promote", "--to", "production", "--version-code", "100", "--rollout", "10"},
		{"rollout", "--percent", "50"},
		{"rollout", "--pause"},
		{"rollout", "--resume"},
		{"rollout", "--complete"},
	}
	want := []string{"", "inProgress", "inProgress", "halted", "inProgress", "completed"}
	for i, step := range steps {
		args := append([]string{"store", step[0], "--platform", "android", "--key", key}, step[1:]...)
		if code := run(t, e, args...); code != 0 {
			t.Fatalf("%v: exit %d, %s", step, code, e.errOut)
		}
		if want[i] == "" {
			continue
		}
		rs := fake.Releases(storePkg, "production")
		if len(rs) != 1 || rs[0].Status != want[i] {
			t.Fatalf("after %v production = %+v", step, rs)
		}
	}
	if rs := fake.Releases(storePkg, "production"); rs[0].UserFraction != 0 {
		t.Fatalf("completed release kept a share: %+v", rs[0])
	}
	var events []string
	for _, r := range api.requestsTo("POST " + storeBase + "/releases") {
		events = append(events, r.Body["event"].(string))
	}
	if strings.Join(events, ",") != "upload,promote,rollout,halt,rollout,complete" {
		t.Fatalf("reported events = %v", events)
	}
	if code := run(t, e, "store", "rollout", "--platform", "android", "--pause", "--key", key); code != 1 || !strings.Contains(e.errOut.String(), "no staged rollout") {
		t.Fatalf("pause with nothing staged: exit %d, %s", code, e.errOut)
	}
}

func TestStoreRequestForADifferentChangeIsRefused(t *testing.T) {
	e, api, fake, key, _ := playSetup(t)
	api.setRoute("POST "+storeBase+"/actions/check", stubReply{200, allowed})
	aab := writeTemp(t, "app.aab", []byte("bundle"))
	if code := run(t, e, "store", "upload", "--platform", "android", "--file", aab, "--track", "beta", "--key", key); code != 0 {
		t.Fatalf("upload: exit %d, %s", code, e.errOut)
	}
	id := uuid.NewString()
	approved := map[string]any{"platform": "android", "op": "promote", "track": "production", "versionCodes": []int64{100}, "userFraction": 0.5}
	api.setRoute("GET "+storeBase+"/actions/"+id, stubReply{200, storeAction(t, id, "approved", approved)})
	code := run(t, e, "store", "promote", "--platform", "android", "--to", "production", "--version-code", "100", "--rollout", "10", "--key", key, "--request", id)
	if code != 1 || !strings.Contains(e.errOut.String(), "approved for a different change") {
		t.Fatalf("exit %d, %s", code, e.errOut)
	}
	if len(api.requestsTo("POST "+storeBase+"/actions/"+id+"/claim")) != 0 || len(fake.Releases(storePkg, "production")) != 0 {
		t.Fatal("a mismatched request was claimed or run")
	}
}

func TestStoreReviewInProgressFailsTheClaimedRequest(t *testing.T) {
	e, api, fake, key, _ := playSetup(t)
	aab := writeTemp(t, "app.aab", []byte("bundle"))
	if code := run(t, e, "store", "upload", "--platform", "android", "--file", aab, "--track", "beta", "--key", key); code != 0 {
		t.Fatalf("upload: exit %d, %s", code, e.errOut)
	}
	fake.SetReviewInProgress(true)
	id := uuid.NewString()
	fields := map[string]any{"platform": "android", "op": "promote", "track": "production", "versionCodes": []int64{100}}
	api.setRoute("GET "+storeBase+"/actions/"+id, stubReply{200, storeAction(t, id, "approved", fields)})
	api.setRoute("POST "+storeBase+"/actions/"+id+"/claim", stubReply{200, storeAction(t, id, "executing", fields)})
	api.setRoute("POST "+storeBase+"/actions/"+id+"/finish", stubReply{200, storeAction(t, id, "failed", fields)})
	code := run(t, e, "store", "promote", "--platform", "android", "--to", "production", "--version-code", "100", "--key", key, "--request", id)
	if code != 1 || !strings.Contains(e.errOut.String(), "a review is in progress in Play Console") {
		t.Fatalf("exit %d, %s", code, e.errOut)
	}
	fin := api.requestsTo("POST " + storeBase + "/actions/" + id + "/finish")
	if len(fin) != 1 || fin[0].Body["outcome"] != "failed" || !strings.Contains(fin[0].Body["message"].(string), "review is in progress") {
		t.Fatalf("finish = %+v", fin)
	}
	if fake.Stats().ReviewsCancelled != 0 {
		t.Fatal("a review was cancelled")
	}
}

func TestStoreReportFailureIsOnlyAWarning(t *testing.T) {
	e, api, fake, key, _ := playSetup(t)
	api.setRoute("POST "+storeBase+"/releases", stubReply{500, `{"status":500,"code":"internal","detail":"boom"}`})
	aab := writeTemp(t, "app.aab", []byte("bundle"))
	if code := run(t, e, "store", "upload", "--platform", "android", "--file", aab, "--track", "internal", "--key", key); code != 0 {
		t.Fatalf("exit %d, %s", code, e.errOut)
	}
	if !strings.Contains(e.errOut.String(), "warning: the store change went through, but PatchPilot did not record it") {
		t.Fatalf("stderr = %s", e.errOut)
	}
	if len(fake.Releases(storePkg, "internal")) != 1 {
		t.Fatal("the upload didn't happen")
	}
}

func TestStoreCommandsWithoutAKeyStopBeforeTheAPI(t *testing.T) {
	api := newStubAPI(t, storeRoutes())
	e := loggedIn(t, api)
	_ = saveProject(e.WorkDir, projectConfig{AppID: mustUUID(appID), AppSlug: "shop"})
	if code := run(t, e, "store", "promote", "--platform", "android", "--to", "production", "--version-code", "1"); code != 1 || !strings.Contains(e.errOut.String(), "PATCHPILOT_PLAY_KEY_FILE") {
		t.Fatalf("exit %d, %s", code, e.errOut)
	}
	if len(api.requests) != 0 {
		t.Fatal("the API was called without a store key")
	}
	if code := run(t, e, "store", "status"); code != 0 || !strings.Contains(e.out.String(), "no key on this machine") {
		t.Fatalf("status without a key: exit %d, %s %s", code, e.out, e.errOut)
	}
	if code := run(t, e, "store", "connect", "--platform", "android", "--key", "x.json"); code != 1 || !strings.Contains(e.errOut.String(), "console") {
		t.Fatalf("connect: exit %d, %s", code, e.errOut)
	}
}
