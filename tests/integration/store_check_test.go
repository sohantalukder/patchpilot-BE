//go:build integration

package integration

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// TestStoreCheck covers /v1/store/check (ADR-0031): the newest live
// production release by version, Play's in-app update priority on Android,
// unknown when nothing comparable is known, and no store URL ever.
func TestStoreCheck(t *testing.T) {
	srv, dl := customerServer(t), deliveryServer(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Store check").GetId()
	app, _ := storeApp(t, srv, owner, org, customerv1.Framework_FRAMEWORK_KOTLIN_MULTIPLATFORM)
	quiet, _ := storeApp(t, srv, owner, org, customerv1.Framework_FRAMEWORK_KOTLIN_MULTIPLATFORM)
	token := mintToken(t, srv, owner, org, "store:write")
	base := "/v1/apps/" + app.GetId() + "/store/releases"
	send := func(body map[string]any) {
		t.Helper()
		if code, out := rest(t, srv, "POST", base, token, body); code != 201 {
			t.Fatalf("report = %d %v", code, out)
		}
	}
	staged := report("promote", "android", "1.3.0", "130", "production", "in_progress")
	staged["rolloutFraction"], staged["inAppUpdatePriority"] = 0.2, 4
	send(report("complete", "android", "1.2.0", "120", "production", "completed"))
	send(staged)
	send(report("upload", "android", "1.4.0", "140", "internal", "completed"))
	send(report("complete", "ios", "2.0.0", "200", "app_store", "completed"))
	send(report("upload", "ios", "2.1.0", "210", "testflight", "ready"))

	check := func(appID, platform, installed string) (int, map[string]any) {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"protocol": 1, "organizationId": org, "appId": appID, "platform": platform, "installedVersion": installed})
		return postJSON(t, dl, "/v1/store/check", b)
	}
	cases := []struct {
		app, platform, installed, status, latest string
		priority                                 any
	}{
		{app.GetId(), "android", "1.2.0", "update_available", "1.3.0", 4.0},
		{app.GetId(), "android", "1.3", "up_to_date", "1.3.0", nil},
		{app.GetId(), "android", "1.10.0", "up_to_date", "1.3.0", nil},
		{app.GetId(), "android", "1.3.0-beta", "unknown", "1.3.0", nil},
		{app.GetId(), "ios", "1.9.9", "update_available", "2.0.0", nil},
		{app.GetId(), "ios", "2.0.0", "up_to_date", "2.0.0", nil},
		{quiet.GetId(), "android", "1.0.0", "unknown", "", nil},
		{uuid.NewString(), "ios", "1.0.0", "unknown", "", nil},
	}
	for _, c := range cases {
		code, out := check(c.app, c.platform, c.installed)
		latest, _ := out["latestVersion"].(string)
		if code != 200 || out["status"] != c.status || latest != c.latest || out["priority"] != c.priority {
			t.Errorf("%s %s: %d %v, want %s %s %v", c.platform, c.installed, code, out, c.status, c.latest, c.priority)
		}
		for k := range out {
			if k != "status" && k != "latestVersion" && k != "priority" {
				t.Errorf("unexpected field %q (no store URL or anything else is sent)", k)
			}
		}
	}

	// Halting the staged release takes it out of the answer.
	halted := report("halt", "android", "1.3.0", "130", "production", "halted")
	halted["rolloutFraction"] = 0.2
	send(halted)
	if code, out := check(app.GetId(), "android", "1.2.0"); code != 200 || out["status"] != "up_to_date" || out["latestVersion"] != "1.2.0" {
		t.Fatalf("after halt = %d %v", code, out)
	}

	for name, body := range map[string]string{
		"protocol 2":    `{"protocol":2,"organizationId":"` + org + `","appId":"` + app.GetId() + `","platform":"ios","installedVersion":"1.0"}`,
		"unknown field": `{"protocol":1,"organizationId":"` + org + `","appId":"` + app.GetId() + `","platform":"ios","installedVersion":"1.0","storeUrl":"x"}`,
		"bad version":   `{"protocol":1,"organizationId":"` + org + `","appId":"` + app.GetId() + `","platform":"ios","installedVersion":"1 0"}`,
		"bad platform":  `{"protocol":1,"organizationId":"` + org + `","appId":"` + app.GetId() + `","platform":"web","installedVersion":"1.0"}`,
		"not an app id": `{"protocol":1,"organizationId":"` + org + `","appId":"x","platform":"ios","installedVersion":"1.0"}`,
	} {
		if code, _ := postJSON(t, dl, "/v1/store/check", []byte(body)); code != 400 {
			t.Errorf("%s = %d, want 400", name, code)
		}
	}
}

func postJSON(t *testing.T, srv *httptest.Server, path string, body []byte) (int, map[string]any) {
	t.Helper()
	res, err := srv.Client().Post(srv.URL+path, "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&out)
	if res.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("%s answered without Cache-Control no-store", path)
	}
	return res.StatusCode, out
}
