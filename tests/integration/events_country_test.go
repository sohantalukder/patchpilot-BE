//go:build integration

package integration

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"connectrpc.com/connect"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// fixedCountry answers every lookup with one country, since test clients connect from loopback.
type fixedCountry string

func (c fixedCountry) Country(netip.Addr) string { return string(c) }

// TestCountryIsRecordedUnlessTheAppTurnsItOff checks the founder's 2026-12-30
// decision: an app records each batch's country by default, only the code is
// stored (no address), it reaches the daily dimensions, and owners and admins
// can turn it off (audited), after which new events carry none.
func TestCountryIsRecordedUnlessTheAppTurnsItOff(t *testing.T) {
	ctx := context.Background()
	srv, dl := customerServer(t), deliveryServerWith(t, fixedCountry("BD"))
	startWorker(t)
	owner, developer := newCustomer(t, "owner"), newCustomer(t, "developer")
	org := newOrgFor(t, orgClient(srv, owner), "Countries").GetId()
	join(t, srv, owner, org, developer, customerv1.Role_ROLE_DEVELOPER)
	s := shipApp(t, srv, owner, org, newTrust(t), 1)

	got, err := appClient(srv, developer).GetApp(ctx, req(&customerv1.GetAppRequest{OrganizationId: org, AppId: s.app}))
	if err != nil || !got.Msg.GetData().GetApp().GetRecordCountry() {
		t.Fatalf("new app record_country = %v %v, want on by default", got, err)
	}

	now := time.Now().UTC()
	recorded(t, dl, eventBatch(s, "install-c1", ev("session_start", "", now.Add(-time.Minute), "")), 1)
	if n := countInOrg(t, org, "SELECT count(*) FROM device_events WHERE installation_id = 'install-c1' AND country = 'BD'"); n != 1 {
		t.Fatalf("%d events stored with country BD, want 1", n)
	}
	rollup(t)
	in, err := analyticsClient(srv, developer).GetAppInsights(ctx, req(&customerv1.GetAppInsightsRequest{OrganizationId: org, AppId: s.app, Days: 7}))
	if err != nil {
		t.Fatal(err)
	}
	var bd int32
	for _, p := range in.Msg.GetData().GetDimensions() {
		if p.GetDimension() == "country" && p.GetValue() == "BD" {
			bd += p.GetInstallations()
		}
	}
	if bd != 1 {
		t.Fatalf("country BD installations = %d, want 1", bd)
	}

	set := func(p person, on bool) (*connect.Response[customerv1.SetAppCountryResponse], error) {
		return appClient(srv, p).SetAppCountry(ctx, req(&customerv1.SetAppCountryRequest{OrganizationId: org, AppId: s.app, RecordCountry: on}))
	}
	_, err = set(developer, false)
	wantCode(t, "developer turning country off", err, connect.CodePermissionDenied)
	off, err := set(owner, false)
	if err != nil || off.Msg.GetData().GetApp().GetRecordCountry() {
		t.Fatalf("owner turning country off = %v %v", off, err)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'app.country_off' AND outcome = 'success'"); n != 1 {
		t.Fatalf("%d audit events for turning country off, want 1", n)
	}
	recorded(t, dl, eventBatch(s, "install-c2", ev("session_start", "", now.Add(-time.Minute), "")), 1)
	if n := countInOrg(t, org, "SELECT count(*) FROM device_events WHERE installation_id = 'install-c2' AND country IS NULL"); n != 1 {
		t.Fatalf("%d events without a country after turning it off, want 1", n)
	}
}
