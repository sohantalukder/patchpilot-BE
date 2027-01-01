//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// TestCodeLinks covers S7 on the server (ADR-0052): code settings and who may
// set them, ownership emails checked against members, release commits from
// CI, auto-assignment by ownership rules recorded without an actor, suspect
// commits and the suggested owner, and tracker links on issues.
func TestCodeLinks(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServer(t)
	owner, dev, viewer := newCustomer(t, "owner"), newCustomer(t, "dev"), newCustomer(t, "viewer")
	outsider := newCustomer(t, "outsider")
	org := newOrgFor(t, orgClient(srv, owner), "Code").GetId()
	app := newApp(t, srv, owner, org, slugFor("code")).GetId()
	join(t, srv, owner, org, dev, customerv1.Role_ROLE_DEVELOPER)
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	mon := monitoringClient(srv, owner)
	if _, err := mon.SetMonitoring(ctx, req(&customerv1.SetMonitoringRequest{OrganizationId: org, AppId: app, Monitoring: "on"})); err != nil {
		t.Fatal(err)
	}

	set := func(p person, s *customerv1.SetCodeSettingsRequest) error {
		s.OrganizationId, s.AppId = org, app
		_, err := monitoringClient(srv, p).SetCodeSettings(ctx, req(s))
		return err
	}
	rules := "path:lib/checkout/** " + strings.ToUpper(dev.Email[:1]) + dev.Email[1:]
	wantCode(t, "a developer setting code settings", set(dev, &customerv1.SetCodeSettingsRequest{OwnershipRules: rules}), connect.CodePermissionDenied)
	wantCode(t, "a mapping without a branch", set(owner, &customerv1.SetCodeSettingsRequest{CodeMappings: "lib/ => https://github.com/acme/shop"}), connect.CodeInvalidArgument)
	wantCode(t, "an owner who isn't a member", set(owner, &customerv1.SetCodeSettingsRequest{OwnershipRules: "path:lib/** " + outsider.Email}), connect.CodeInvalidArgument)
	wantCode(t, "a Linear tracker", set(owner, &customerv1.SetCodeSettingsRequest{Trackers: "linear https://linear.app/acme"}), connect.CodeInvalidArgument)
	if err := set(owner, &customerv1.SetCodeSettingsRequest{CodeMappings: "lib/ => https://github.com/acme/shop main", OwnershipRules: rules,
		Trackers: "github https://github.com/acme/shop\njira https://acme.atlassian.net 10000 10001", AutoAssign: true}); err != nil {
		t.Fatal(err)
	}
	got, err := monitoringClient(srv, viewer).GetCodeSettings(ctx, req(&customerv1.GetCodeSettingsRequest{OrganizationId: org, AppId: app}))
	if d := got.Msg.GetData(); err != nil || !d.GetAutoAssign() || d.GetMappings()[0].GetRepository() != "https://github.com/acme/shop" ||
		len(d.GetTrackerList()) != 2 || d.GetTrackerList()[1].GetProjectId() != "10000" || d.GetOwnershipRules() != rules {
		t.Fatalf("code settings = %v, %v", got, err)
	}

	// Commits from CI.
	token := mintToken(t, srv, owner, org, "apps:read", "symbols:write")
	sha := func(c string) string { return strings.Repeat(c, 40) }
	day := time.Now().UTC().Add(-48 * time.Hour).Format(time.RFC3339)
	commits := []any{
		map[string]any{"sha": sha("a"), "author": "Dana Lee", "time": day, "subject": "Retry submit", "files": []string{"lib/checkout/service.dart"}},
		map[string]any{"sha": sha("b"), "author": "Sam Ortiz", "time": day, "subject": "Docs", "files": []string{"README.md"}},
	}
	put := func(body map[string]any) int {
		code, _ := rest(t, srv, "PUT", "/v1/apps/"+app+"/commits", token, body)
		return code
	}
	if code := put(map[string]any{"platform": "android", "appVersion": "4.2.0", "appBuild": "412", "commits": commits}); code != 200 {
		t.Fatalf("commits upload = %d", code)
	}
	if code := put(map[string]any{"platform": "android", "appVersion": "4.2.0", "appBuild": "412",
		"commits": []any{map[string]any{"sha": "abc", "author": "x", "time": day, "subject": "x", "files": []string{}}}}); code != 400 {
		t.Fatalf("a short SHA = %d, want 400", code)
	}
	rc, err := mon.GetReleaseCommits(ctx, req(&customerv1.GetReleaseCommitsRequest{OrganizationId: org, AppId: app, Platform: "android", AppVersion: "4.2.0", AppBuild: "412"}))
	if err != nil || len(rc.Msg.GetData().GetCommits()) != 2 || rc.Msg.GetData().GetCommits()[0].GetAuthor() != "Dana Lee" {
		t.Fatalf("release commits = %v, %v", rc, err)
	}
	_, err = mon.GetReleaseCommits(ctx, req(&customerv1.GetReleaseCommitsRequest{OrganizationId: org, AppId: app, Platform: "android", AppVersion: "4.1.0", AppBuild: "411"}))
	wantCode(t, "commits of a build without any", err, connect.CodeNotFound)
	latest, err := mon.GetReleaseCommits(ctx, req(&customerv1.GetReleaseCommitsRequest{OrganizationId: org, AppId: app, AppVersion: "4.2.0"}))
	if err != nil || latest.Msg.GetData().GetAppBuild() != "412" || latest.Msg.GetData().GetPlatform() != "android" || len(latest.Msg.GetData().GetCommits()) != 2 {
		t.Fatalf("the version's newest commits = %v, %v", latest, err)
	}

	// A new issue whose top in-app frame is under lib/checkout/ goes to the developer.
	installation := "install-" + uuid.NewString()[:8]
	_, ans, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	tok := ans["token"].(string)
	e := monitorRecord(t, "error", map[string]any{"handled": true, "mechanism": "captured",
		"exceptions": []any{map[string]any{"type": "CheckoutError", "language": "dart", "frames": []any{
			map[string]any{"function": "submit", "file": "package:shop/checkout/service.dart", "line": 88, "inApp": true}}}}})
	postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, tok, newV7(t), e))
	drain(t)
	number := int32(countInOrg(t, org, "SELECT number FROM app_issues WHERE app_id = $1 AND type = 'CheckoutError'", app))
	if n := countInOrg(t, org, "SELECT count(*) FROM app_issues WHERE app_id = $1 AND number = $2 AND assignee_id = $3", app, number, dev.ID); n != 1 {
		t.Fatal("the issue wasn't assigned to its owner")
	}
	act, err := mon.ListIssueActivity(ctx, req(&customerv1.ListIssueActivityRequest{OrganizationId: org, AppId: app, Number: number}))
	if err != nil || len(act.Msg.GetData().GetEntries()) != 1 || act.Msg.GetData().GetEntries()[0].GetActorId() != "" || act.Msg.GetData().GetEntries()[0].GetValue() != dev.ID.String() {
		t.Fatalf("activity = %v, %v", act, err)
	}

	code := func(p person) *customerv1.GetIssueCodeData {
		t.Helper()
		r, err := monitoringClient(srv, p).GetIssueCode(ctx, req(&customerv1.GetIssueCodeRequest{OrganizationId: org, AppId: app, Number: number,
			Platform: "android", AppVersion: "4.2.0", AppBuild: "412", Files: []string{"package:shop/checkout/service.dart"}, Type: "CheckoutError"}))
		if err != nil {
			t.Fatal(err)
		}
		return r.Msg.GetData()
	}
	c := code(viewer)
	if !c.GetHasCommits() || len(c.GetSuspects()) != 1 || c.GetSuspects()[0].GetCommit().GetSha() != sha("a") || c.GetOwnerId() != dev.ID.String() || c.GetOwnerRule() != "path:lib/checkout/**" {
		t.Fatalf("issue code = %v", c)
	}

	// Tracker links.
	link := func(p person, url string) (*customerv1.IssueLink, error) {
		r, err := monitoringClient(srv, p).AddIssueLink(ctx, req(&customerv1.AddIssueLinkRequest{OrganizationId: org, AppId: app, Number: number, Url: url}))
		if err != nil {
			return nil, err
		}
		return r.Msg.GetData(), nil
	}
	_, err = link(viewer, "https://github.com/acme/shop/issues/981")
	wantCode(t, "a viewer linking", err, connect.CodePermissionDenied)
	_, err = link(dev, "http://github.com/acme/shop/issues/981")
	wantCode(t, "an http link", err, connect.CodeInvalidArgument)
	l, err := link(dev, "https://github.com/acme/shop/issues/981")
	if err != nil {
		t.Fatal(err)
	}
	_, err = link(dev, "https://github.com/acme/shop/issues/981")
	wantCode(t, "the same link twice", err, connect.CodeInvalidArgument)
	if links := code(owner).GetLinks(); len(links) != 1 || links[0].GetCreatedBy() != dev.ID.String() {
		t.Fatalf("links = %v", links)
	}
	if _, err := monitoringClient(srv, dev).RemoveIssueLink(ctx, req(&customerv1.RemoveIssueLinkRequest{OrganizationId: org, AppId: app, Number: number, Id: l.GetId()})); err != nil {
		t.Fatal(err)
	}
	if len(code(owner).GetLinks()) != 0 {
		t.Fatal("the link stayed")
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM app_issue_activity WHERE app_id = $1 AND kind = 'link'", app); n != 2 {
		t.Fatalf("%d link activity entries, want 2", n)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action IN ('monitoring.code_settings_set', 'monitoring.commits', 'issue.link_add', 'issue.link_remove') AND outcome = 'success'"); n != 4 {
		t.Fatalf("%d audited code link changes, want 4", n)
	}
}
