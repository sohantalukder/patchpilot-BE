//go:build integration

package integration

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// TestIssueTriage covers Sentry parity S1 slices 1 and 2 (docs/plans/sentry-parity.md):
// the priority an issue opens with, who may change it and the audit, the
// priority and sub-state filters, and each sub-state from the stored dates
// and hourly counts; then assignment (members only, cleared when they
// leave), the assignee filter, comments and the activity list; then resolve in
// the next release and each ignore condition, through real events.
func TestIssueTriage(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServer(t)
	owner, viewer := newCustomer(t, "owner"), newCustomer(t, "viewer")
	org := newOrgFor(t, orgClient(srv, owner), "Triage").GetId()
	app := newApp(t, srv, owner, org, slugFor("tri")).GetId()
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	mon := monitoringClient(srv, owner)
	if _, err := mon.SetMonitoring(ctx, req(&customerv1.SetMonitoringRequest{OrganizationId: org, AppId: app, Monitoring: "on"})); err != nil {
		t.Fatal(err)
	}
	installation := "install-" + uuid.NewString()[:8]
	_, ans, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	tok := ans["token"].(string)
	for _, typ := range []string{"CartError", "PayError", "SyncError", "OldError", "PatchPilotTestError"} {
		e := map[string]any{"handled": true, "mechanism": "captured",
			"exceptions": []any{map[string]any{"type": typ, "language": "dart", "frames": []any{map[string]any{"function": typ + ".run", "file": "package:shop/a.dart", "inApp": true}}}}}
		if typ == "PatchPilotTestError" {
			e["fingerprint"] = []any{"patchpilot-test-error"}
		}
		if c, a, _ := postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, tok, newV7(t), monitorRecord(t, "error", e))); c != 202 || a["accepted"] != float64(1) {
			t.Fatalf("records = %d %v", c, a)
		}
	}
	drain(t)

	list := func(f *customerv1.IssueFilter) map[string]*customerv1.Issue {
		t.Helper()
		r, err := mon.ListIssues(ctx, req(&customerv1.ListIssuesRequest{OrganizationId: org, AppId: app, Days: 30, Filter: f}))
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]*customerv1.Issue{}
		for _, i := range r.Msg.GetData().GetIssues() {
			out[i.GetType()] = i
		}
		return out
	}
	all := list(nil)
	if len(all) != 5 || all["CartError"].GetPriority() != "high" || all["PatchPilotTestError"].GetPriority() != "low" || all["CartError"].GetSubstatus() != "new" {
		t.Fatalf("issues = %v", all)
	}

	number := all["PayError"].GetNumber()
	_, err := monitoringClient(srv, viewer).SetIssuePriority(ctx, req(&customerv1.SetIssuePriorityRequest{OrganizationId: org, AppId: app, Number: number, Priority: "low"}))
	wantCode(t, "a viewer setting priority", err, connect.CodePermissionDenied)
	_, err = mon.SetIssuePriority(ctx, req(&customerv1.SetIssuePriorityRequest{OrganizationId: org, AppId: app, Number: number, Priority: "urgent"}))
	wantCode(t, "an unknown priority", err, connect.CodeInvalidArgument)
	_, err = mon.SetIssuePriority(ctx, req(&customerv1.SetIssuePriorityRequest{OrganizationId: org, AppId: app, Number: 999, Priority: "low"}))
	wantCode(t, "a missing issue", err, connect.CodeNotFound)
	if _, err := mon.SetIssuePriority(ctx, req(&customerv1.SetIssuePriorityRequest{OrganizationId: org, AppId: app, Number: number, Priority: "medium"})); err != nil {
		t.Fatal(err)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'issue.priority_medium' AND outcome = 'success'"); n != 1 {
		t.Fatalf("%d priority audit events, want 1", n)
	}
	if got := list(&customerv1.IssueFilter{Priority: "medium"}); len(got) != 1 || got["PayError"] == nil {
		t.Fatalf("medium priority = %v", got)
	}

	// SyncError: 12 events this hour against none before is escalating; OldError,
	// first seen 10 days ago, is ongoing; CartError regressed today.
	ownerExec(t, org, `INSERT INTO app_issue_hours (org_id, app_id, issue_id, hour, events, verified, kept)
		SELECT org_id, app_id, id, date_trunc('hour', now()), 12, 0, 0 FROM app_issues WHERE app_id = $1 AND type = 'SyncError'
		ON CONFLICT (org_id, app_id, issue_id, hour) DO UPDATE SET events = 12`, app)
	ownerExec(t, org, "UPDATE app_issues SET first_seen = now() - interval '10 days' WHERE app_id = $1 AND type = 'OldError'", app)
	ownerExec(t, org, "UPDATE app_issues SET regressed_at = now() WHERE app_id = $1 AND type = 'CartError'", app)
	all = list(nil)
	for typ, want := range map[string]string{"SyncError": "escalating", "OldError": "ongoing", "CartError": "regressed", "PayError": "new"} {
		if got := all[typ].GetSubstatus(); got != want {
			t.Errorf("%s substatus = %q, want %q", typ, got, want)
		}
	}
	if got := list(&customerv1.IssueFilter{Substatus: "escalating"}); len(got) != 1 || got["SyncError"] == nil {
		t.Fatalf("escalating = %v", got)
	}
	// The same 12 events against a steady 60 an hour over the week before are not escalating.
	ownerExec(t, org, `INSERT INTO app_issue_hours (org_id, app_id, issue_id, hour, events, verified, kept)
		SELECT org_id, app_id, id, date_trunc('hour', now()) - interval '3 hours', 5040, 0, 0 FROM app_issues WHERE app_id = $1 AND type = 'SyncError'`, app)
	if got := list(nil)["SyncError"].GetSubstatus(); got != "new" {
		t.Fatalf("SyncError against a busy week = %q, want new", got)
	}
	iss, err := mon.GetIssue(ctx, req(&customerv1.GetIssueRequest{OrganizationId: org, AppId: app, Number: all["CartError"].GetNumber()}))
	if err != nil || iss.Msg.GetData().GetIssue().GetSubstatus() != "regressed" {
		t.Fatalf("GetIssue = %v, %v", iss, err)
	}
	_, err = mon.ListIssues(ctx, req(&customerv1.ListIssuesRequest{OrganizationId: org, AppId: app, Filter: &customerv1.IssueFilter{Substatus: "hot"}}))
	wantCode(t, "an unknown substatus filter", err, connect.CodeInvalidArgument)

	// Slice 2: assignee, comments and activity.
	cart := all["CartError"].GetNumber()
	assign := func(p person, who string) error {
		_, err := monitoringClient(srv, p).SetIssueAssignee(ctx, req(&customerv1.SetIssueAssigneeRequest{OrganizationId: org, AppId: app, Number: cart, AssigneeId: who}))
		return err
	}
	stranger := newCustomer(t, "stranger")
	wantCode(t, "a viewer assigning", assign(viewer, owner.ID.String()), connect.CodePermissionDenied)
	wantCode(t, "assigning someone outside the organization", assign(owner, stranger.ID.String()), connect.CodeInvalidArgument)
	if err := assign(owner, viewer.ID.String()); err != nil {
		t.Fatal(err)
	}
	byFilter := func(p person, who string) map[string]*customerv1.Issue {
		t.Helper()
		r, err := monitoringClient(srv, p).ListIssues(ctx, req(&customerv1.ListIssuesRequest{OrganizationId: org, AppId: app, Days: 30, Filter: &customerv1.IssueFilter{Assignee: who}}))
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]*customerv1.Issue{}
		for _, i := range r.Msg.GetData().GetIssues() {
			out[i.GetType()] = i
		}
		return out
	}
	if got := byFilter(viewer, "me"); len(got) != 1 || got["CartError"].GetAssigneeId() != viewer.ID.String() || got["CartError"].GetAssigneeName() == "" {
		t.Fatalf("assigned to me = %v", got)
	}
	if got := byFilter(owner, "none"); len(got) != 4 || got["CartError"] != nil {
		t.Fatalf("unassigned = %v", got)
	}
	if _, err := mon.SetIssueState(ctx, req(&customerv1.SetIssueStateRequest{OrganizationId: org, AppId: app, Numbers: []int32{cart, cart}, State: "resolved"})); err != nil {
		t.Fatal(err)
	}
	if _, err := mon.SetIssueState(ctx, req(&customerv1.SetIssueStateRequest{OrganizationId: org, AppId: app, Numbers: []int32{cart}, State: "resolved"})); err != nil {
		t.Fatal(err)
	}
	comment, err := monitoringClient(srv, viewer).AddIssueComment(ctx, req(&customerv1.AddIssueCommentRequest{OrganizationId: org, AppId: app, Number: cart, Body: "  <b>Seen on the Pixel 8 only</b>  "}))
	if err != nil {
		t.Fatal(err)
	}
	_, err = mon.AddIssueComment(ctx, req(&customerv1.AddIssueCommentRequest{OrganizationId: org, AppId: app, Number: cart, Body: "   "}))
	wantCode(t, "an empty comment", err, connect.CodeInvalidArgument)
	_, err = mon.AddIssueComment(ctx, req(&customerv1.AddIssueCommentRequest{OrganizationId: org, AppId: app, Number: 999, Body: "x"}))
	wantCode(t, "a comment on no issue", err, connect.CodeNotFound)
	acts, err := monitoringClient(srv, viewer).ListIssueActivity(ctx, req(&customerv1.ListIssueActivityRequest{OrganizationId: org, AppId: app, Number: cart}))
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, e := range acts.Msg.GetData().GetEntries() {
		kinds = append(kinds, e.GetKind()+":"+e.GetValue())
	}
	want := []string{"assignee:" + viewer.ID.String(), "state:resolved", "comment:"}
	if len(kinds) != 3 || kinds[0] != want[0] || kinds[1] != want[1] || kinds[2] != want[2] {
		t.Fatalf("activity = %v, want %v (one state entry for a duplicated number and a no-op)", kinds, want)
	}
	if e := acts.Msg.GetData().GetEntries(); e[0].GetValueName() == "" || e[0].GetActorName() == "" || e[2].GetBody() != "<b>Seen on the Pixel 8 only</b>" {
		t.Fatalf("activity names and body = %v", e)
	}
	id := comment.Msg.GetData().GetEntry().GetId()
	_, err = mon.DeleteIssueComment(ctx, req(&customerv1.DeleteIssueCommentRequest{OrganizationId: org, AppId: app, Id: id}))
	wantCode(t, "deleting someone else's comment", err, connect.CodeNotFound)
	if _, err := monitoringClient(srv, viewer).DeleteIssueComment(ctx, req(&customerv1.DeleteIssueCommentRequest{OrganizationId: org, AppId: app, Id: id})); err != nil {
		t.Fatal(err)
	}
	_, err = monitoringClient(srv, stranger).ListIssueActivity(ctx, req(&customerv1.ListIssueActivityRequest{OrganizationId: org, AppId: app, Number: cart}))
	wantCode(t, "another organization reading activity", err, connect.CodeNotFound)

	// Leaving the organization clears the assignment; the activity keeps the entry.
	members, err := orgClient(srv, owner).ListMembers(ctx, req(&customerv1.ListMembersRequest{OrganizationId: org}))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range members.Msg.GetData().GetMembers() {
		if m.GetIdentityId() == viewer.ID.String() {
			if _, err := orgClient(srv, owner).RemoveMember(ctx, req(&customerv1.RemoveMemberRequest{OrganizationId: org, MemberId: m.GetId()})); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got := byFilter(owner, ""); got["CartError"].GetAssigneeId() != "" {
		t.Fatalf("assignee after leaving = %q", got["CartError"].GetAssigneeId())
	}

	// Slice 3: resolve in the next release, ignore until a condition.
	crash := func(typ, version string) {
		t.Helper()
		e := map[string]any{"handled": true, "mechanism": "captured",
			"exceptions": []any{map[string]any{"type": typ, "language": "dart", "frames": []any{map[string]any{"function": typ + ".run", "file": "package:shop/a.dart", "inApp": true}}}}}
		b := monitorBatch(t, org, app, installation, tok, newV7(t), monitorRecord(t, "error", e))
		b["sessions"].([]any)[0].(map[string]any)["code"].(map[string]any)["appVersion"] = version
		if c, a, _ := postMonitor(t, in, "/v1/monitor/records", b); c != 202 || a["accepted"] != float64(1) {
			t.Fatalf("records = %d %v", c, a)
		}
		drain(t)
	}
	setState := func(typ string, r *customerv1.SetIssueStateRequest) {
		t.Helper()
		r.OrganizationId, r.AppId, r.Numbers = org, app, []int32{all[typ].GetNumber()}
		if _, err := mon.SetIssueState(ctx, req(r)); err != nil {
			t.Fatal(err)
		}
	}
	state := func(typ string) *customerv1.Issue {
		t.Helper()
		r, err := mon.GetIssue(ctx, req(&customerv1.GetIssueRequest{OrganizationId: org, AppId: app, Number: all[typ].GetNumber()}))
		if err != nil {
			t.Fatal(err)
		}
		return r.Msg.GetData().GetIssue()
	}
	setState("PayError", &customerv1.SetIssueStateRequest{State: "resolved", NextRelease: true})
	if got := state("PayError"); got.GetResolvedVersion() != "4.2.0" {
		t.Fatalf("resolved version = %q", got.GetResolvedVersion())
	}
	crash("PayError", "4.2.0 (hotfix)")
	if got := state("PayError").GetState(); got != "resolved" {
		t.Fatalf("an event from the resolved version reopened the issue: %s", got)
	}
	crash("PayError", "4.10.0")
	if got := state("PayError"); got.GetState() != "unresolved" || got.GetRegressedTime() == nil || got.GetResolvedVersion() != "" {
		t.Fatalf("an event from a newer version = %v", got)
	}
	setState("SyncError", &customerv1.SetIssueStateRequest{State: "ignored", IgnoreEvents: 2})
	crash("SyncError", "4.2.0")
	if got := state("SyncError"); got.GetState() != "ignored" || got.GetIgnoreEventsLeft() != 1 {
		t.Fatalf("after one of two events = %v", got)
	}
	crash("SyncError", "4.2.0")
	if got := state("SyncError").GetState(); got != "unresolved" {
		t.Fatalf("after two of two events = %s", got)
	}
	setState("OldError", &customerv1.SetIssueStateRequest{State: "ignored", IgnoreHours: 1})
	crash("OldError", "4.2.0")
	if got := state("OldError").GetState(); got != "ignored" {
		t.Fatalf("within its hour = %s", got)
	}
	ownerExec(t, org, "UPDATE app_issues SET ignore_until = now() - interval '1 minute' WHERE app_id = $1 AND type = 'OldError'", app)
	crash("OldError", "4.2.0")
	if got := state("OldError").GetState(); got != "unresolved" {
		t.Fatalf("after its hour = %s", got)
	}
	setState("CartError", &customerv1.SetIssueStateRequest{State: "unresolved"})
	setState("CartError", &customerv1.SetIssueStateRequest{State: "ignored", IgnoreUntilEscalating: true})
	crash("CartError", "4.2.0")
	if got := state("CartError").GetState(); got != "ignored" {
		t.Fatalf("not escalating = %s", got)
	}
	ownerExec(t, org, `UPDATE app_issue_hours SET events = 50 WHERE app_id = $1 AND hour = date_trunc('hour', now())
		AND issue_id = (SELECT id FROM app_issues WHERE app_id = $1 AND type = 'CartError')`, app)
	crash("CartError", "4.2.0")
	if got := state("CartError").GetState(); got != "unresolved" {
		t.Fatalf("escalating = %s", got)
	}
	_, err = mon.SetIssueState(ctx, req(&customerv1.SetIssueStateRequest{OrganizationId: org, AppId: app, Numbers: []int32{cart}, State: "resolved", IgnoreHours: 2}))
	wantCode(t, "an ignore condition on a resolve", err, connect.CodeInvalidArgument)

	// Slice 4: search, sort with paging, bulk assignment.
	page := func(f *customerv1.IssueFilter, size int32, token string) ([]string, string) {
		t.Helper()
		r, err := mon.ListIssues(ctx, req(&customerv1.ListIssuesRequest{OrganizationId: org, AppId: app, Days: 30, Filter: f, PageSize: size, PageToken: token}))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, i := range r.Msg.GetData().GetIssues() {
			out = append(out, i.GetType())
		}
		return out, r.Msg.GetData().GetNextPageToken()
	}
	if got, _ := page(&customerv1.IssueFilter{Search: "pay"}, 50, ""); len(got) != 1 || got[0] != "PayError" {
		t.Fatalf("search pay = %v", got)
	}
	if got, _ := page(&customerv1.IssueFilter{Search: fmt.Sprintf("#%d", all["OldError"].GetNumber())}, 50, ""); len(got) != 1 || got[0] != "OldError" {
		t.Fatalf("search by number = %v", got)
	}
	if got, _ := page(&customerv1.IssueFilter{Search: "100%_"}, 50, ""); len(got) != 0 {
		t.Fatalf("wildcards matched as wildcards: %v", got)
	}
	// SyncError holds the 5,040-event hour, so it leads by events; paging by two walks all five once.
	var seen []string
	token := ""
	for range 5 {
		got, next := page(&customerv1.IssueFilter{Sort: "events"}, 2, token)
		seen = append(seen, got...)
		if token = next; token == "" {
			break
		}
	}
	if len(seen) != 5 || seen[0] != "SyncError" {
		t.Fatalf("by events, two a page = %v", seen)
	}
	if got, _ := page(&customerv1.IssueFilter{Sort: "priority"}, 50, ""); got[len(got)-1] != "PatchPilotTestError" {
		t.Fatalf("by priority, the low test error isn't last: %v", got)
	}
	_, err = mon.ListIssues(ctx, req(&customerv1.ListIssuesRequest{OrganizationId: org, AppId: app, Filter: &customerv1.IssueFilter{Sort: "random"}}))
	wantCode(t, "an unknown sort", err, connect.CodeInvalidArgument)
	_, err = mon.ListIssues(ctx, req(&customerv1.ListIssuesRequest{OrganizationId: org, AppId: app, Filter: &customerv1.IssueFilter{Sort: "events"}, PageToken: "bogus"}))
	wantCode(t, "a bad page token", err, connect.CodeInvalidArgument)
	numbers := []int32{all["PayError"].GetNumber(), all["SyncError"].GetNumber(), 999}
	r, err := mon.SetIssueAssignee(ctx, req(&customerv1.SetIssueAssigneeRequest{OrganizationId: org, AppId: app, Numbers: numbers, AssigneeId: owner.ID.String()}))
	if err != nil || r.Msg.GetData().GetChanged() != 2 {
		t.Fatalf("bulk assign = %v, %v", r, err)
	}
	if got := byFilter(owner, "me"); len(got) != 2 || got["PayError"] == nil || got["SyncError"] == nil {
		t.Fatalf("assigned to me after bulk = %v", got)
	}

	// Slice 5: the tag breakdown over kept events.
	tagged := map[string]any{"handled": true, "mechanism": "captured", "tags": map[string]any{"screen": "checkout"},
		"exceptions": []any{map[string]any{"type": "PayError", "language": "dart", "frames": []any{map[string]any{"function": "PayError.run", "file": "package:shop/a.dart", "inApp": true}}}}}
	if c, a, _ := postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, tok, newV7(t), monitorRecord(t, "error", tagged))); c != 202 || a["accepted"] != float64(1) {
		t.Fatalf("records = %d %v", c, a)
	}
	drain(t)
	tags, err := monitoringClient(srv, owner).ListIssueTags(ctx, req(&customerv1.ListIssueTagsRequest{OrganizationId: org, AppId: app, Number: all["PayError"].GetNumber(), Days: 30}))
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string][]*customerv1.IssueTagValue{}
	for _, v := range tags.Msg.GetData().GetValues() {
		byKey[v.GetKey()] = append(byKey[v.GetKey()], v)
	}
	if v := byKey["app_version"]; len(v) != 3 || v[0].GetEvents() != 2 || v[0].GetValue() != "4.2.0" || v[0].GetTotal() != 4 {
		t.Fatalf("app versions = %v", v)
	}
	if v := byKey["device"]; len(v) != 1 || v[0].GetValue() != "Pixel 8" || v[0].GetEvents() != 4 {
		t.Fatalf("devices = %v", v)
	}
	if v := byKey["tag:screen"]; len(v) != 1 || v[0].GetValue() != "checkout" || v[0].GetTotal() != 1 {
		t.Fatalf("custom tag = %v", v)
	}
	_, err = monitoringClient(srv, stranger).ListIssueTags(ctx, req(&customerv1.ListIssueTagsRequest{OrganizationId: org, AppId: app, Number: 1}))
	wantCode(t, "another organization reading tags", err, connect.CodeNotFound)

	// Slice 6: merging issues.
	pay, sync, old := state("PayError"), state("SyncError"), state("OldError")
	_, err = mon.MergeIssues(ctx, req(&customerv1.MergeIssuesRequest{OrganizationId: org, AppId: app, Target: pay.GetNumber(), Numbers: []int32{pay.GetNumber()}}))
	wantCode(t, "merging an issue into itself", err, connect.CodeNotFound)
	_, err = monitoringClient(srv, stranger).MergeIssues(ctx, req(&customerv1.MergeIssuesRequest{OrganizationId: org, AppId: app, Target: pay.GetNumber(), Numbers: []int32{sync.GetNumber()}}))
	wantCode(t, "another organization merging", err, connect.CodeNotFound)
	m, err := mon.MergeIssues(ctx, req(&customerv1.MergeIssuesRequest{OrganizationId: org, AppId: app, Target: pay.GetNumber(), Numbers: []int32{sync.GetNumber(), old.GetNumber(), 999}}))
	if err != nil || m.Msg.GetData().GetMerged() != 2 {
		t.Fatalf("merge = %v, %v", m, err)
	}
	merged := state("PayError")
	if merged.GetTotalEvents() != pay.GetTotalEvents()+sync.GetTotalEvents()+old.GetTotalEvents() || !merged.GetFirstSeenTime().AsTime().Equal(old.GetFirstSeenTime().AsTime()) {
		t.Fatalf("merged counts = %d events from %v", merged.GetTotalEvents(), merged.GetFirstSeenTime().AsTime())
	}
	viaOld, err := mon.GetIssue(ctx, req(&customerv1.GetIssueRequest{OrganizationId: org, AppId: app, Number: sync.GetNumber()}))
	if err != nil || viaOld.Msg.GetData().GetIssue().GetNumber() != pay.GetNumber() {
		t.Fatalf("old number = %v, %v", viaOld, err)
	}
	crash("SyncError", "4.2.0")
	if got := list(nil); got["SyncError"] != nil || got["PayError"].GetTotalEvents() != merged.GetTotalEvents()+1 {
		t.Fatalf("a new SyncError event didn't join the merged issue: %v", got)
	}
	acts, err = mon.ListIssueActivity(ctx, req(&customerv1.ListIssueActivityRequest{OrganizationId: org, AppId: app, Number: pay.GetNumber()}))
	if err != nil {
		t.Fatal(err)
	}
	last := acts.Msg.GetData().GetEntries()[len(acts.Msg.GetData().GetEntries())-1]
	if last.GetKind() != "merge" || last.GetValue() != fmt.Sprintf("#%d, #%d", min(sync.GetNumber(), old.GetNumber()), max(sync.GetNumber(), old.GetNumber())) {
		t.Fatalf("merge activity = %v", last)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'issue.merge' AND outcome = 'success'"); n != 1 {
		t.Fatalf("%d merge audit events", n)
	}

	// Slice 7: bookmarks and saved searches belong to one member.
	dev := newCustomer(t, "dev")
	join(t, srv, owner, org, dev, customerv1.Role_ROLE_DEVELOPER)
	if _, err := monitoringClient(srv, dev).SetIssueBookmark(ctx, req(&customerv1.SetIssueBookmarkRequest{OrganizationId: org, AppId: app, Number: pay.GetNumber(), Bookmarked: true})); err != nil {
		t.Fatal(err)
	}
	_, err = monitoringClient(srv, dev).SetIssueBookmark(ctx, req(&customerv1.SetIssueBookmarkRequest{OrganizationId: org, AppId: app, Number: 999, Bookmarked: true}))
	wantCode(t, "bookmarking no issue", err, connect.CodeNotFound)
	marked := func(p person) []string {
		t.Helper()
		r, err := monitoringClient(srv, p).ListIssues(ctx, req(&customerv1.ListIssuesRequest{OrganizationId: org, AppId: app, Days: 30, Filter: &customerv1.IssueFilter{BookmarkedOnly: true}}))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, i := range r.Msg.GetData().GetIssues() {
			if !i.GetBookmarked() {
				t.Fatalf("a bookmarked-only list holds an issue not bookmarked: %v", i)
			}
			out = append(out, i.GetType())
		}
		return out
	}
	if got := marked(dev); len(got) != 1 || got[0] != "PayError" {
		t.Fatalf("dev's bookmarks = %v", got)
	}
	if got := marked(owner); len(got) != 0 {
		t.Fatalf("the owner sees the dev's bookmark: %v", got)
	}
	if _, err := monitoringClient(srv, dev).SetIssueBookmark(ctx, req(&customerv1.SetIssueBookmarkRequest{OrganizationId: org, AppId: app, Number: pay.GetNumber()})); err != nil {
		t.Fatal(err)
	}
	if got := marked(dev); len(got) != 0 {
		t.Fatalf("after removing = %v", got)
	}
	devMon := monitoringClient(srv, dev)
	saved, err := devMon.SaveSearch(ctx, req(&customerv1.SaveSearchRequest{OrganizationId: org, AppId: app, Name: " Mine, high ", Days: 30,
		Filter: &customerv1.IssueFilter{Assignee: "me", Priority: "high", Sort: "events"}}))
	if err != nil || saved.Msg.GetData().GetSearch().GetName() != "Mine, high" || saved.Msg.GetData().GetSearch().GetFilter().GetAssignee() != "me" {
		t.Fatalf("save = %v, %v", saved, err)
	}
	_, err = devMon.SaveSearch(ctx, req(&customerv1.SaveSearchRequest{OrganizationId: org, AppId: app, Name: "bad", Filter: &customerv1.IssueFilter{Sort: "random"}}))
	wantCode(t, "saving an unknown sort", err, connect.CodeInvalidArgument)
	for i := range 19 {
		if _, err := devMon.SaveSearch(ctx, req(&customerv1.SaveSearchRequest{OrganizationId: org, AppId: app, Name: fmt.Sprint("s", i), Filter: &customerv1.IssueFilter{}})); err != nil {
			t.Fatal(err)
		}
	}
	_, err = devMon.SaveSearch(ctx, req(&customerv1.SaveSearchRequest{OrganizationId: org, AppId: app, Name: "21st", Filter: &customerv1.IssueFilter{}}))
	wantCode(t, "a 21st saved search", err, connect.CodeAborted)
	list21, err := devMon.ListSavedSearches(ctx, req(&customerv1.ListSavedSearchesRequest{OrganizationId: org, AppId: app}))
	if err != nil || len(list21.Msg.GetData().GetSearches()) != 20 || list21.Msg.GetData().GetSearches()[0].GetFilter().GetSort() != "events" {
		t.Fatalf("saved searches = %v, %v", list21, err)
	}
	ownerList, _ := mon.ListSavedSearches(ctx, req(&customerv1.ListSavedSearchesRequest{OrganizationId: org, AppId: app}))
	if len(ownerList.Msg.GetData().GetSearches()) != 0 {
		t.Fatal("the owner sees the dev's saved searches")
	}
	searchID := saved.Msg.GetData().GetSearch().GetId()
	_, err = mon.DeleteSavedSearch(ctx, req(&customerv1.DeleteSavedSearchRequest{OrganizationId: org, AppId: app, Id: searchID}))
	wantCode(t, "deleting someone else's saved search", err, connect.CodeNotFound)
	if _, err := devMon.DeleteSavedSearch(ctx, req(&customerv1.DeleteSavedSearchRequest{OrganizationId: org, AppId: app, Id: searchID})); err != nil {
		t.Fatal(err)
	}

	// Grouping rules: owners and admins set them, a bad line is named, and new errors follow them.
	_, err = devMon.SetGroupingRules(ctx, req(&customerv1.SetGroupingRulesRequest{OrganizationId: org, AppId: app, Rules: "type:X -> x"}))
	wantCode(t, "a developer setting grouping rules", err, connect.CodePermissionDenied)
	_, err = mon.SetGroupingRules(ctx, req(&customerv1.SetGroupingRulesRequest{OrganizationId: org, AppId: app, Rules: "# fine\ntype:Timeout*"}))
	if wantCode(t, "a rule with no action", err, connect.CodeInvalidArgument); !strings.Contains(err.Error(), "line 2") {
		t.Fatalf("error doesn't name the line: %v", err)
	}
	if _, err := mon.SetGroupingRules(ctx, req(&customerv1.SetGroupingRulesRequest{OrganizationId: org, AppId: app, Rules: "type:Timeout* -> timeouts\n"})); err != nil {
		t.Fatal(err)
	}
	if got, _ := devMon.GetGroupingRules(ctx, req(&customerv1.GetGroupingRulesRequest{OrganizationId: org, AppId: app})); got.Msg.GetData().GetRules() != "type:Timeout* -> timeouts\n" {
		t.Fatalf("rules = %q", got.Msg.GetData().GetRules())
	}
	crash("TimeoutA", "4.2.0")
	crash("TimeoutB", "4.2.0")
	if got := list(nil); got["TimeoutA"] == nil || got["TimeoutB"] != nil || got["TimeoutA"].GetTotalEvents() != 2 {
		t.Fatalf("two timeout types didn't share one issue: %v", got)
	}

	// Similar issues: same type, and the same culprit or message.
	sim, err := devMon.ListSimilarIssues(ctx, req(&customerv1.ListSimilarIssuesRequest{OrganizationId: org, AppId: app, Number: list(nil)["CartError"].GetNumber()}))
	if err != nil || len(sim.Msg.GetData().GetIssues()) != 0 {
		t.Fatalf("CartError has no look-alike: %v, %v", sim, err)
	}
	ownerExec(t, org, "UPDATE app_issues SET type = 'CartError', culprit = (SELECT culprit FROM app_issues WHERE app_id = $1 AND type = 'CartError' LIMIT 1) WHERE app_id = $1 AND type = 'TimeoutA'", app)
	sim, err = devMon.ListSimilarIssues(ctx, req(&customerv1.ListSimilarIssuesRequest{OrganizationId: org, AppId: app, Number: all["CartError"].GetNumber()}))
	if err != nil || len(sim.Msg.GetData().GetIssues()) != 1 || !sim.Msg.GetData().GetIssues()[0].GetSameCulprit() {
		t.Fatalf("similar = %v, %v", sim, err)
	}
}
