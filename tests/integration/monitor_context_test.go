//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// TestMoreContext covers S6 on the server (ADR-0051): message issues and
// their priority from the level, extra data, the view hierarchy shown only
// with sensitive reads, device class, country when the app records it,
// scrubbing rules (who may set them, refused lines, applied at intake) and
// the new tag breakdown and Explore dimensions.
func TestMoreContext(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServerWith(t, fixedCountry("SE"))
	owner, dev, viewer := newCustomer(t, "owner"), newCustomer(t, "dev"), newCustomer(t, "viewer")
	org := newOrgFor(t, orgClient(srv, owner), "Context").GetId()
	app := newApp(t, srv, owner, org, slugFor("cx")).GetId()
	join(t, srv, owner, org, dev, customerv1.Role_ROLE_DEVELOPER)
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	mon := monitoringClient(srv, owner)
	if _, err := mon.SetMonitoring(ctx, req(&customerv1.SetMonitoringRequest{OrganizationId: org, AppId: app, Monitoring: "on"})); err != nil {
		t.Fatal(err)
	}

	// Scrubbing rules: owners and admins set them; a line that doesn't parse is refused.
	set := func(p person, rules string) error {
		_, err := monitoringClient(srv, p).SetScrubRules(ctx, req(&customerv1.SetScrubRulesRequest{OrganizationId: org, AppId: app, Rules: rules}))
		return err
	}
	wantCode(t, "a developer setting scrubbing rules", set(dev, "key: email"), connect.CodePermissionDenied)
	wantCode(t, "a rule that doesn't parse", set(owner, "hide: x"), connect.CodeInvalidArgument)
	if err := set(owner, "text: order-????\nkey: email"); err != nil {
		t.Fatal(err)
	}
	got, err := monitoringClient(srv, viewer).GetScrubRules(ctx, req(&customerv1.GetScrubRulesRequest{OrganizationId: org, AppId: app}))
	if err != nil || got.Msg.GetData().GetRules() != "text: order-????\nkey: email" {
		t.Fatalf("rules = %v, %v", got, err)
	}

	installation := "install-" + uuid.NewString()[:8]
	_, ans, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	tok := ans["token"].(string)
	message := func(text, level string) map[string]any {
		return monitorRecord(t, "error", map[string]any{"handled": true, "mechanism": "message", "level": level,
			"exceptions": []any{map[string]any{"type": "Message", "message": text, "language": "dart", "frames": []any{}}}})
	}
	checkout := monitorRecord(t, "error", map[string]any{"handled": true, "mechanism": "captured", "level": "warning",
		"exceptions": []any{map[string]any{"type": "CheckoutError", "message": "order-1234 declined", "language": "dart", "frames": []any{}}},
		"tags":       map[string]any{"email": "a@b.example", "plan": "pro"},
		"extra":      map[string]any{"cart": "order-5678", "items": 4, "nested": map[string]any{"a": 1}},
		"viewHierarchy": map[string]any{"class": "DecorView", "width": 390, "height": 844, "visible": true, "text": "secret",
			"children": []any{map[string]any{"class": "Button", "identifier": "pay", "x": 10, "y": 700, "width": 370, "height": 44, "visible": true}}}})
	b := monitorBatch(t, org, app, installation, tok, newV7(t), checkout, message("Cache cleared", "info"), message("Forged", "verbose"))
	b["device"].(map[string]any)["memoryTotalBytes"] = 8 << 30
	b["device"].(map[string]any)["processorCount"] = 8
	if c, a, _ := postMonitor(t, in, "/v1/monitor/records", b); c != 202 || a["accepted"] != float64(2) || a["invalid"] != float64(1) {
		t.Fatalf("records = %d %v, want the unknown level invalid", c, a)
	}
	drain(t)
	if n := countInOrg(t, org, "SELECT count(*) FROM app_issues WHERE app_id = $1 AND type = 'Message' AND mechanism = 'message' AND priority = 'low'", app); n != 1 {
		t.Fatalf("%d low-priority info message issues", n)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM app_issues WHERE app_id = $1 AND type = 'CheckoutError' AND priority = 'medium'", app); n != 1 {
		t.Fatalf("%d medium-priority warning issues", n)
	}
	number := int32(countInOrg(t, org, "SELECT number FROM app_issues WHERE app_id = $1 AND type = 'CheckoutError'", app))

	event := func(p person, sensitive bool) *customerv1.IssueEvent {
		t.Helper()
		r, err := monitoringClient(srv, p).ListIssueEvents(ctx, req(&customerv1.ListIssueEventsRequest{OrganizationId: org, AppId: app, Number: number, IncludeSensitive: sensitive}))
		if err != nil || len(r.Msg.GetData().GetEvents()) != 1 {
			t.Fatalf("events = %v, %v", r, err)
		}
		return r.Msg.GetData().GetEvents()[0]
	}
	e := event(owner, true)
	if e.GetLevel() != "warning" || e.GetCountry() != "SE" || e.GetDevice()["class"] != "high" || e.GetExceptions()[0].GetMessage() != "[filtered] declined" ||
		e.GetTags()["email"] != "" || e.GetTags()["plan"] != "pro" || e.GetExtra()["cart"] != `"[filtered]"` || e.GetExtra()["items"] != "4" || e.GetExtra()["nested"] != "" {
		t.Fatalf("event = %v", e)
	}
	v := e.GetViewHierarchy()
	if v.GetClass() != "DecorView" || len(v.GetChildren()) != 1 || v.GetChildren()[0].GetIdentifier() != "pay" || strings.Contains(v.String(), "secret") {
		t.Fatalf("view hierarchy = %v", v)
	}
	if event(viewer, false).GetViewHierarchy() != nil {
		t.Fatal("the view hierarchy without a sensitive read")
	}

	tags, err := mon.ListIssueTags(ctx, req(&customerv1.ListIssueTagsRequest{OrganizationId: org, AppId: app, Number: number}))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, tv := range tags.Msg.GetData().GetValues() {
		seen[tv.GetKey()] = tv.GetValue()
	}
	if seen["country"] != "SE" || seen["device_class"] != "high" || seen["level"] != "warning" {
		t.Fatalf("tag values = %v", seen)
	}
	run, err := mon.RunExplore(ctx, req(&customerv1.RunExploreRequest{OrganizationId: org, AppId: app,
		Spec: &customerv1.ExploreSpec{Dataset: "errors", Measure: "count", GroupBy: "level", Query: "country:SE", Days: 1}}))
	if err != nil || len(run.Msg.GetData().GetGroups()) != 2 {
		t.Fatalf("explore by level in SE = %v, %v", run, err)
	}

	// An app that doesn't record country keeps none.
	ownerExec(t, org, "UPDATE apps SET record_country = false WHERE id = $1", app)
	postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, tok, newV7(t), message("Later", "error")))
	drain(t)
	if n := countInOrg(t, org, "SELECT count(*) FROM app_error_events WHERE app_id = $1 AND record->>'exceptions' LIKE '%Later%' AND record ? 'country'", app); n != 0 {
		t.Fatal("a country was kept with record_country off")
	}
}
