//go:build integration

package integration

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	adminv1 "github.com/sohantalukder/patchpilot/internal/gen/admin/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/admin/v1/adminv1connect"
)

// TestStaffSeeOnlyPlatformTotals checks the P7 gate's "staff has
// aggregate-only access": operations staff read totals that name no tenant,
// support staff are refused and audited, the staff API serves no customer
// analytics route, and the staff database role can't read events or rollups.
func TestStaffSeeOnlyPlatformTotals(t *testing.T) {
	ctx := context.Background()
	srv, dl := customerServer(t), deliveryServer(t)
	staff := staffServer(t, "mfa")
	startWorker(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Platform totals").GetId()
	s := shipApp(t, srv, owner, org, newTrust(t), 1)
	recorded(t, dl, eventBatch(s, "install-plat", ev("session_start", "", time.Now(), "")), 1)
	rollup(t)

	ops, sam := newStaff(t, "ops"), newStaff(t, "support-sam")
	grant := func(p person, role string) {
		t.Helper()
		if _, err := pool(t, ownerURL).Exec(ctx, "INSERT INTO staff.role_assignments (identity_id, role) VALUES ($1, $2)", p.ID, role); err != nil {
			t.Fatal(err)
		}
	}
	grant(ops, "operations")
	grant(sam, "support")
	client := func(p person) adminv1connect.OperationsClient {
		return adminv1connect.NewOperationsClient(staff.Client(), staff.URL, connect.WithProtoJSON(),
			connect.WithInterceptors(withHeaders(staffOrigin, staffAccount.cookie+"="+p.Token)))
	}

	res, err := client(ops).GetPlatformUsage(ctx, req(&adminv1.GetPlatformUsageRequest{Days: 7}))
	if err != nil {
		t.Fatalf("platform usage: %v", err)
	}
	days := res.Msg.GetData().GetDays()
	if len(days) == 0 || days[len(days)-1].GetDay() != day(time.Now()) || days[len(days)-1].GetActiveInstallations() < 1 || days[len(days)-1].GetApps() < 1 {
		t.Fatalf("platform usage = %v, want today with at least this app's installation", days)
	}
	if raw := res.Msg.String(); strings.Contains(raw, org) || strings.Contains(raw, s.app) {
		t.Fatalf("platform usage names a tenant: %s", raw)
	}

	_, err = client(sam).GetPlatformUsage(ctx, req(&adminv1.GetPlatformUsageRequest{Days: 7}))
	wantCode(t, "support staff reading platform usage", err, connect.CodePermissionDenied)
	var denied int
	if err := pool(t, ownerURL).QueryRow(ctx, "SELECT count(*) FROM staff.audit_events WHERE action = 'platform.usage' AND outcome = 'denied' AND actor_id = $1", sam.ID).Scan(&denied); err != nil || denied != 1 {
		t.Fatalf("denied audit events = %d %v, want 1", denied, err)
	}
	_, err = client(ops).GetPlatformUsage(ctx, req(&adminv1.GetPlatformUsageRequest{Days: 91}))
	wantCode(t, "period over 90 days", err, connect.CodeInvalidArgument)

	for _, path := range []string{"/customer.v1.Analytics/GetAppUsage", "/customer.v1.Analytics/DeleteInstallationData", "/v1/events"} {
		res, err := staff.Client().Post(staff.URL+path, "application/json", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusNotFound {
			t.Errorf("staff API %s = %d, want 404", path, res.StatusCode)
		}
	}
	admin := pool(t, adminURL)
	for _, q := range []string{"SELECT count(*) FROM device_events", "SELECT count(*) FROM telemetry_daily_installs", "SELECT count(*) FROM telemetry_daily_funnel", "SELECT count(*) FROM telemetry_dirty_days"} {
		if _, err := admin.Exec(ctx, q); sqlState(err) != "42501" {
			t.Errorf("%q as pp_admin_api: %v, want permission denied", q, err)
		}
	}
}
