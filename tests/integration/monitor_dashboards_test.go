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

// TestDashboards covers U7 (ADR-0047): templates, who may edit, the version
// check against lost edits, duplicates, refusals, tenancy and the audit trail.
func TestDashboards(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	owner, dev, viewer, stranger := newCustomer(t, "owner"), newCustomer(t, "dev"), newCustomer(t, "viewer"), newCustomer(t, "stranger")
	org := newOrgFor(t, orgClient(srv, owner), "Dashboards").GetId()
	app := newApp(t, srv, owner, org, slugFor("db")).GetId()
	newOrgFor(t, orgClient(srv, stranger), "Elsewhere")
	join(t, srv, owner, org, dev, customerv1.Role_ROLE_DEVELOPER)
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	create := func(p person, r *customerv1.CreateDashboardRequest) (*customerv1.Dashboard, error) {
		r.OrganizationId, r.AppId = org, app
		res, err := monitoringClient(srv, p).CreateDashboard(ctx, req(r))
		if err != nil {
			return nil, err
		}
		return res.Msg.GetData().GetDashboard(), nil
	}

	health, err := create(dev, &customerv1.CreateDashboardRequest{Template: "session-health"})
	if err != nil || health.GetName() != "Mobile session health" || health.GetDays() != 7 || len(health.GetWidgets()) != 8 || health.GetVersion() != 1 {
		t.Fatalf("from a template = %v, %v", health, err)
	}
	if _, err := create(owner, &customerv1.CreateDashboardRequest{Template: "errors", Name: "Our errors"}); err != nil {
		t.Fatal(err)
	}
	if _, err := create(owner, &customerv1.CreateDashboardRequest{Template: "performance"}); err != nil {
		t.Fatal(err)
	}
	_, err = create(viewer, &customerv1.CreateDashboardRequest{Template: "errors"})
	wantCode(t, "a viewer creating", err, connect.CodePermissionDenied)
	_, err = create(owner, &customerv1.CreateDashboardRequest{Template: "vitals"})
	wantCode(t, "an unknown template", err, connect.CodeInvalidArgument)
	_, err = create(owner, &customerv1.CreateDashboardRequest{Name: "Bad", Widgets: []*customerv1.DashboardWidget{{Id: "a", Title: "T", Kind: "bar", Width: 1, Dataset: "spans", Measure: "count", Query: "op:db"}}})
	wantCode(t, "a bad widget", err, connect.CodeInvalidArgument)
	_, err = create(stranger, &customerv1.CreateDashboardRequest{Template: "errors"})
	wantCode(t, "another organization creating", err, connect.CodeNotFound)

	// Everyone who reads monitoring sees the dashboards.
	list, err := monitoringClient(srv, viewer).ListDashboards(ctx, req(&customerv1.ListDashboardsRequest{OrganizationId: org, AppId: app}))
	if err != nil || len(list.Msg.GetData().GetDashboards()) != 3 || list.Msg.GetData().GetDashboards()[0].GetName() != "App performance" ||
		list.Msg.GetData().GetDashboards()[0].GetWidgetCount() != 7 || len(list.Msg.GetData().GetDashboards()[0].GetWidgets()) != 0 {
		t.Fatalf("list = %v, %v", list, err)
	}
	get := func(p person, id string) (*customerv1.Dashboard, error) {
		r, err := monitoringClient(srv, p).GetDashboard(ctx, req(&customerv1.GetDashboardRequest{OrganizationId: org, AppId: app, Id: id}))
		if err != nil {
			return nil, err
		}
		return r.Msg.GetData().GetDashboard(), nil
	}
	got, err := get(viewer, health.GetId())
	if err != nil || len(got.GetWidgets()) != 8 || got.GetWidgets()[0].GetMeasure() != "crash_free" || !strings.Contains(got.GetUpdatedBy(), "dev") {
		t.Fatalf("get = %v, %v", got, err)
	}
	_, err = get(stranger, health.GetId())
	wantCode(t, "another organization reading", err, connect.CodeNotFound)
	_, err = get(viewer, uuid.NewString())
	wantCode(t, "an unknown dashboard", err, connect.CodeNotFound)

	// Saving names the version read; a stale save is refused.
	update := func(p person, version int32, name string, widgets []*customerv1.DashboardWidget) (*customerv1.Dashboard, error) {
		r, err := monitoringClient(srv, p).UpdateDashboard(ctx, req(&customerv1.UpdateDashboardRequest{OrganizationId: org, AppId: app, Id: health.GetId(),
			Version: version, Name: name, Days: 14, Widgets: widgets}))
		if err != nil {
			return nil, err
		}
		return r.Msg.GetData().GetDashboard(), nil
	}
	saved, err := update(owner, 1, "Health", got.GetWidgets()[:2])
	if err != nil || saved.GetVersion() != 2 {
		t.Fatalf("update = %v, %v", saved, err)
	}
	_, err = update(dev, 1, "Health (dev)", got.GetWidgets())
	wantCode(t, "a stale save", err, connect.CodeAborted)
	_, err = update(viewer, 2, "Viewer", nil)
	wantCode(t, "a viewer saving", err, connect.CodePermissionDenied)
	if got, _ = get(viewer, health.GetId()); got.GetName() != "Health" || len(got.GetWidgets()) != 2 || got.GetDays() != 14 {
		t.Fatalf("after the save = %v", got)
	}

	// A duplicate is a create with the same widgets.
	dup, err := create(dev, &customerv1.CreateDashboardRequest{Name: "Health copy", Days: got.GetDays(), Widgets: got.GetWidgets()})
	if err != nil || len(dup.GetWidgets()) != 2 || dup.GetId() == health.GetId() {
		t.Fatalf("duplicate = %v, %v", dup, err)
	}
	_, err = monitoringClient(srv, viewer).DeleteDashboard(ctx, req(&customerv1.DeleteDashboardRequest{OrganizationId: org, AppId: app, Id: dup.GetId()}))
	wantCode(t, "a viewer deleting", err, connect.CodePermissionDenied)
	if _, err := monitoringClient(srv, dev).DeleteDashboard(ctx, req(&customerv1.DeleteDashboardRequest{OrganizationId: org, AppId: app, Id: dup.GetId()})); err != nil {
		t.Fatal(err)
	}
	_, err = get(owner, dup.GetId())
	wantCode(t, "a deleted dashboard", err, connect.CodeNotFound)
	if got := auditOutcomes(t, uuid.MustParse(org), "dashboard.update"); !strings.Contains(got, "success") || !strings.Contains(got, "denied") {
		t.Fatalf("update audit = %q", got)
	}
}
