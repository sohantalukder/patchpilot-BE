//go:build integration

package integration

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// TestIssueQuery covers the Issues list's data (U3, ADR-0043): the query
// language on issue fields and on kept events, the review mark, value
// suggestions, the last 24 hours on every listed issue, and a saved query.
func TestIssueQuery(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServer(t)
	owner, viewer, stranger := newCustomer(t, "owner"), newCustomer(t, "viewer"), newCustomer(t, "stranger")
	org := newOrgFor(t, orgClient(srv, owner), "Issue query").GetId()
	app := newApp(t, srv, owner, org, slugFor("iq")).GetId()
	newOrgFor(t, orgClient(srv, stranger), "Elsewhere")
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	mon := monitoringClient(srv, owner)
	if _, err := mon.SetMonitoring(ctx, req(&customerv1.SetMonitoringRequest{OrganizationId: org, AppId: app, Monitoring: "on"})); err != nil {
		t.Fatal(err)
	}
	installation := "install-" + uuid.NewString()[:8]
	_, ans, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	tok := ans["token"].(string)
	send := func(e map[string]any) {
		t.Helper()
		c, a, _ := postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, tok, newV7(t), monitorRecord(t, "error", e)))
		if c != 202 {
			t.Fatalf("records = %d %v", c, a)
		}
		drain(t)
	}
	send(map[string]any{"handled": true, "mechanism": "captured", "tags": map[string]any{"flavor": "beta"},
		"exceptions": []any{map[string]any{"type": "TimeoutError", "message": "timed out after 30 s", "language": "dart",
			"frames": []any{map[string]any{"function": "Api.send", "file": "package:shop/api.dart", "line": 3, "inApp": true}}}}})
	send(map[string]any{"handled": false, "mechanism": "dartFlutter",
		"exceptions": []any{map[string]any{"type": "CartError", "message": "no element", "language": "dart",
			"frames": []any{map[string]any{"function": "Cart.pay", "file": "package:shop/cart.dart", "line": 12, "inApp": true}}}}})

	list := func(p person, query string) map[string]*customerv1.Issue {
		t.Helper()
		r, err := monitoringClient(srv, p).ListIssues(ctx, req(&customerv1.ListIssuesRequest{OrganizationId: org, AppId: app, Filter: &customerv1.IssueFilter{Query: query}}))
		if err != nil {
			t.Fatalf("%q: %v", query, err)
		}
		out := map[string]*customerv1.Issue{}
		for _, i := range r.Msg.GetData().GetIssues() {
			out[i.GetType()] = i
		}
		return out
	}
	names := func(m map[string]*customerv1.Issue) string {
		var s []string
		for k := range m {
			s = append(s, k)
		}
		slices.Sort(s)
		return strings.Join(s, ",")
	}
	all := list(owner, "")
	cart := all["CartError"].GetNumber()
	if len(all["CartError"].GetHourly()) != 24 || len(all["TimeoutError"].GetHourly()) != 24 {
		t.Fatalf("hourly on the list = %v", all)
	}
	for query, want := range map[string]string{
		"level:fatal":              "CartError",
		"!level:fatal":             "TimeoutError",
		"is:handled is:unresolved": "TimeoutError",
		"flavor:beta":              "TimeoutError",
		"!flavor:beta":             "CartError",
		`device:"Pixel 8" channel:production release:4.2.0 os:15 build:412`: "CartError,TimeoutError",
		"release:9.9.9":               "",
		"timed out":                   "TimeoutError",
		`"no element" type:cart`:      "CartError",
		"#" + strconv.Itoa(int(cart)): "CartError",
		"is:for_review":               "CartError,TimeoutError",
		"is:resolved":                 "",
		"assigned:me":                 "",
	} {
		if got := names(list(viewer, query)); got != want {
			t.Errorf("%q = %q, want %q", query, got, want)
		}
	}

	// The review mark: owners mark, viewers can't, a regression would bring it back.
	timeout := all["TimeoutError"].GetNumber()
	_, err := monitoringClient(srv, viewer).MarkIssuesReviewed(ctx, req(&customerv1.MarkIssuesReviewedRequest{OrganizationId: org, AppId: app, Numbers: []int32{timeout}}))
	wantCode(t, "a viewer marking reviewed", err, connect.CodePermissionDenied)
	_, err = monitoringClient(srv, stranger).MarkIssuesReviewed(ctx, req(&customerv1.MarkIssuesReviewedRequest{OrganizationId: org, AppId: app, Numbers: []int32{timeout}}))
	wantCode(t, "another organization marking reviewed", err, connect.CodeNotFound)
	_, err = mon.MarkIssuesReviewed(ctx, req(&customerv1.MarkIssuesReviewedRequest{OrganizationId: org, AppId: app}))
	wantCode(t, "marking no issues", err, connect.CodeInvalidArgument)
	r, err := mon.MarkIssuesReviewed(ctx, req(&customerv1.MarkIssuesReviewedRequest{OrganizationId: org, AppId: app, Numbers: []int32{timeout, 999}}))
	if err != nil || r.Msg.GetData().GetMarked() != 1 {
		t.Fatalf("mark reviewed = %v, %v", r, err)
	}
	if got := list(owner, "is:for_review"); names(got) != "CartError" || !got["CartError"].GetForReview() {
		t.Fatalf("for review after the mark = %v", got)
	}
	if got := list(owner, "is:reviewed"); names(got) != "TimeoutError" || got["TimeoutError"].GetForReview() {
		t.Fatalf("reviewed = %v", got)
	}
	acts, err := mon.ListIssueActivity(ctx, req(&customerv1.ListIssueActivityRequest{OrganizationId: org, AppId: app, Number: timeout}))
	if err != nil || len(acts.Msg.GetData().GetEntries()) != 1 || acts.Msg.GetData().GetEntries()[0].GetKind() != "reviewed" {
		t.Fatalf("activity = %v, %v", acts, err)
	}

	if _, err := mon.SetIssueAssignee(ctx, req(&customerv1.SetIssueAssigneeRequest{OrganizationId: org, AppId: app, Numbers: []int32{cart}, AssigneeId: owner.ID.String()})); err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{"assigned:me", "assigned:" + strings.ToUpper(owner.Email), "is:assigned", "assigned:" + owner.ID.String()} {
		if got := names(list(owner, query)); got != "CartError" {
			t.Errorf("%q = %q", query, got)
		}
	}
	if got := names(list(viewer, "assigned:me")); got != "" {
		t.Errorf("the viewer's assigned:me = %q", got)
	}
	for _, bad := range []string{"is:open", "priority:urgent", `device:"Pixel`, strings.Repeat("a ", 21)} {
		_, err := mon.ListIssues(ctx, req(&customerv1.ListIssuesRequest{OrganizationId: org, AppId: app, Filter: &customerv1.IssueFilter{Query: bad}}))
		wantCode(t, "query "+bad, err, connect.CodeInvalidArgument)
	}

	// Suggestions come from kept events.
	suggest := func(key, text string) []*customerv1.SearchValue {
		t.Helper()
		r, err := monitoringClient(srv, viewer).SuggestIssueSearch(ctx, req(&customerv1.SuggestIssueSearchRequest{OrganizationId: org, AppId: app, Key: key, Text: text}))
		if err != nil {
			t.Fatalf("suggest %q: %v", key, err)
		}
		return r.Msg.GetData().GetValues()
	}
	if v := suggest("device", "pix"); len(v) != 1 || v[0].GetValue() != "Pixel 8" || v[0].GetEvents() != 2 {
		t.Fatalf("device values = %v", v)
	}
	if v := suggest("", ""); len(v) != 1 || v[0].GetValue() != "flavor" {
		t.Fatalf("tag keys = %v", v)
	}
	if v := suggest("flavor", ""); len(v) != 1 || v[0].GetValue() != "beta" {
		t.Fatalf("flavor values = %v", v)
	}
	if v := suggest("release", "9"); len(v) != 0 {
		t.Fatalf("release 9 = %v", v)
	}
	_, err = mon.SuggestIssueSearch(ctx, req(&customerv1.SuggestIssueSearchRequest{OrganizationId: org, AppId: app, Key: "priority"}))
	wantCode(t, "suggesting an issue key", err, connect.CodeInvalidArgument)
	_, err = monitoringClient(srv, stranger).SuggestIssueSearch(ctx, req(&customerv1.SuggestIssueSearchRequest{OrganizationId: org, AppId: app, Key: "device"}))
	wantCode(t, "another organization's suggestions", err, connect.CodeNotFound)

	// A saved search keeps its query; a bad one is refused when saved.
	saved, err := mon.SaveSearch(ctx, req(&customerv1.SaveSearchRequest{OrganizationId: org, AppId: app, Name: "Fatal", Filter: &customerv1.IssueFilter{Query: "level:fatal"}}))
	if err != nil || saved.Msg.GetData().GetSearch().GetFilter().GetQuery() != "level:fatal" {
		t.Fatalf("save = %v, %v", saved, err)
	}
	_, err = mon.SaveSearch(ctx, req(&customerv1.SaveSearchRequest{OrganizationId: org, AppId: app, Name: "Bad", Filter: &customerv1.IssueFilter{Query: "is:open"}}))
	wantCode(t, "saving a bad query", err, connect.CodeInvalidArgument)
}
