package cli

import (
	"crypto/rand"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/storeapi/appstore"
	"github.com/sohantalukder/patchpilot/internal/storeapi/storetest"
)

func TestStoreIOSUploadSubmitAndPhasedRelease(t *testing.T) {
	fake := storetest.NewAppStore(t)
	ascApp := fake.AddApp(storePkg)
	group := fake.AddBetaGroup(ascApp, "Team")
	api := newStubAPI(t, storeRoutes())
	keyFile := writeTemp(t, "AuthKey.p8", fake.P8)
	e := newTestEnv(t, "", map[string]string{envToken: testToken, envAPIURL: api.URL,
		"PATCHPILOT_ASC_KEY_FILE": keyFile, "PATCHPILOT_ASC_KEY_ID": fake.KeyID, "PATCHPILOT_ASC_ISSUER_ID": fake.IssuerID})
	e.Stores.AppStore = []appstore.Option{appstore.WithTestServer(fake.URL, fake.Client)}
	_ = saveProject(e.WorkDir, projectConfig{AppID: mustUUID(appID), AppSlug: "shop"})
	ipa := make([]byte, 150<<10)
	_, _ = rand.Read(ipa)

	if code := run(t, e, "store", "upload", "--platform", "ios", "--file", writeTemp(t, "app.ipa", ipa), "--version", "1.2.0", "--build", "45", "--testflight-group", "Team"); code != 0 {
		t.Fatalf("upload: exit %d, %s", code, e.errOut)
	}
	if builds := fake.BetaGroupBuilds(group); len(builds) != 1 {
		t.Fatalf("TestFlight group builds = %v", builds)
	}
	if fake.PartsCarriedToken() {
		t.Fatal("the API token went to an upload part")
	}
	up := api.requestsTo("POST " + storeBase + "/releases")
	if len(up) != 1 || up[0].Body["track"] != "testflight" || up[0].Body["status"] != "ready" || up[0].Body["storeBuildId"] == nil {
		t.Fatalf("upload report = %+v", up)
	}

	id := uuid.NewString()
	fields := map[string]any{"platform": "ios", "op": "submit", "appVersion": "1.2.0", "build": "45", "phased": true}
	api.setRoute("POST "+storeBase+"/actions/check", stubReply{200, `{"decision":"approval_required","request":` + storeAction(t, id, "awaiting_approval", fields) + `}`})
	submit := []string{"store", "submit", "--platform", "ios", "--version", "1.2.0", "--build", "45", "--phased"}
	if code := run(t, e, submit...); code != 3 || len(fake.Submissions()) != 0 {
		t.Fatalf("submit: exit %d, %d submissions, %s", code, len(fake.Submissions()), e.errOut)
	}
	api.setRoute("GET "+storeBase+"/actions/"+id, stubReply{200, storeAction(t, id, "approved", fields)})
	api.setRoute("POST "+storeBase+"/actions/"+id+"/claim", stubReply{200, storeAction(t, id, "executing", fields)})
	api.setRoute("POST "+storeBase+"/actions/"+id+"/finish", stubReply{200, storeAction(t, id, "succeeded", fields)})
	if code := run(t, e, append(submit, "--request", id)...); code != 0 {
		t.Fatalf("submit --request: exit %d, %s", code, e.errOut)
	}
	subs := fake.Submissions()
	if len(subs) != 1 || subs[0].State != "WAITING_FOR_REVIEW" {
		t.Fatalf("submissions = %+v", subs)
	}
	version := subs[0].Versions[0]
	if p := fake.Phased(version); p == nil || p.State != "INACTIVE" {
		t.Fatalf("phased = %+v", p)
	}

	api.setRoute("POST "+storeBase+"/actions/check", stubReply{200, allowed})
	for _, step := range []struct{ flag, state, event string }{{"--pause", "PAUSED", "halt"}, {"--resume", "ACTIVE", "rollout"}, {"--complete", "COMPLETE", "complete"}} {
		if code := run(t, e, "store", "rollout", "--platform", "ios", "--version", "1.2.0", step.flag); code != 0 {
			t.Fatalf("%s: exit %d, %s", step.flag, code, e.errOut)
		}
		if p := fake.Phased(version); p.State != step.state {
			t.Fatalf("after %s phased = %+v", step.flag, p)
		}
		reports := api.requestsTo("POST " + storeBase + "/releases")
		if last := reports[len(reports)-1].Body; last["event"] != step.event || last["build"] != "45" || last["track"] != "app_store" {
			t.Fatalf("%s report = %v", step.flag, last)
		}
	}
	if code := run(t, e, "store", "status", "--platform", "ios"); code != 0 || !strings.Contains(e.out.String(), "Live from App Store Connect") {
		t.Fatalf("status: exit %d, %s %s", code, e.out, e.errOut)
	}
	noKeyLeaked(t, e, api, string(fake.P8))
}
