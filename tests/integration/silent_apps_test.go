//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// TestSilentApps covers insights slice 3: an app with a live rollout is
// called silent once its devices, which reported before, say nothing for a
// day; an app that never reported is not, and a new report clears it.
func TestSilentApps(t *testing.T) {
	ctx := context.Background()
	srv, dl := customerServer(t), deliveryServer(t)
	startWorker(t)
	owner, stranger := newCustomer(t, "owner"), newCustomer(t, "stranger")
	org := newOrgFor(t, orgClient(srv, owner), "Silent apps").GetId()
	strangerOrg := newOrgFor(t, orgClient(srv, stranger), "Elsewhere").GetId()
	s := shipApp(t, srv, owner, org, newTrust(t), 1)
	rollout(t, srv, s, createDeployment(t, srv, s, s.update, "staging", 10000)["id"].(string), 10000)
	silent := func() []*customerv1.SilentApp {
		t.Helper()
		res, err := analyticsClient(srv, owner).ListSilentApps(ctx, req(&customerv1.ListSilentAppsRequest{OrganizationId: org}))
		if err != nil {
			t.Fatal(err)
		}
		return res.Msg.GetData().GetApps()
	}

	if got := silent(); len(got) != 0 {
		t.Fatalf("an app that never reported is silent: %v", got)
	}
	recorded(t, dl, eventBatch(s, "install-quiet", ev("session_start", s.update, time.Now().Add(-48*time.Hour), "")), 1)
	if got := silent(); len(got) != 1 || got[0].GetAppId() != s.app || got[0].GetName() == "" || got[0].GetLastReportTime() == nil {
		t.Fatalf("after two quiet days = %v, want this app", got)
	}
	recorded(t, dl, eventBatch(s, "install-quiet", ev("session_start", s.update, time.Now(), "")), 1)
	if got := silent(); len(got) != 0 {
		t.Fatalf("after a new report = %v, want none", got)
	}
	_, err := analyticsClient(srv, stranger).ListSilentApps(ctx, req(&customerv1.ListSilentAppsRequest{OrganizationId: org}))
	wantCode(t, "another organization's silent apps", err, connect.CodeNotFound)
	if res, err := analyticsClient(srv, stranger).ListSilentApps(ctx, req(&customerv1.ListSilentAppsRequest{OrganizationId: strangerOrg})); err != nil || len(res.Msg.GetData().GetApps()) != 0 {
		t.Fatalf("own empty organization = %v %v", res, err)
	}
}
