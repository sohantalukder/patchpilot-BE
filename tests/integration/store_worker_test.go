//go:build integration

package integration

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/webhooks"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/storeapi/appstore"
	"github.com/sohantalukder/patchpilot/internal/storeapi/play"
	"github.com/sohantalukder/patchpilot/internal/storeapi/storetest"
)

// TestStoreWorkerWithSavedKeys covers the worker's store jobs (ADR-0031)
// against the fake stores: a saved key is verified, a status sync reads the
// store, queued actions run once (production ones after a second member's
// approval) and are audited and sent as webhooks, a failure is recorded with
// a safe message, and a sealed key copied to another row doesn't open.
func TestStoreWorkerWithSavedKeys(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	f := newFakeStores(t)
	startStoreWorker(t, f)
	owner, approver, manager := newCustomer(t, "owner"), newCustomer(t, "approver"), newCustomer(t, "manager")
	org := newOrgFor(t, orgClient(srv, owner), "Store worker").GetId()
	join(t, srv, owner, org, approver, customerv1.Role_ROLE_APPROVER)
	join(t, srv, owner, org, manager, customerv1.Role_ROLE_RELEASE_MANAGER)
	app, pkg := storeApp(t, srv, owner, org, customerv1.Framework_FRAMEWORK_NATIVE)
	f.play.AddApp(pkg)
	ascApp := f.appStore.AddApp(pkg)
	rcv := newReceiver(t)
	if _, err := webhooksClient(srv, owner).CreateWebhook(ctx, req(&customerv1.CreateWebhookRequest{OrganizationId: org, Url: rcv.URL,
		EventTypes: []string{webhooks.StorePromoted, webhooks.StoreSynced, webhooks.StoreSubmitted}})); err != nil {
		t.Fatal(err)
	}
	sc := storeClient(srv, manager)
	android, ios := customerv1.Platform_PLATFORM_ANDROID, customerv1.Platform_PLATFORM_IOS

	// The CLI ships build 100 to the internal track with the customer's own key, and reports it.
	cli, err := play.New(ctx, storetest.ServiceAccountJSON(t), play.WithTestServer(f.play.URL, f.play.Client))
	if err != nil {
		t.Fatal(err)
	}
	aab := bytes.Repeat([]byte{1}, 2048)
	code, err := cli.Upload(ctx, pkg, bytes.NewReader(aab), int64(len(aab)), "internal", play.Release{Status: play.StatusCompleted}, nil)
	if err != nil || code != 100 {
		t.Fatalf("upload = %d %v", code, err)
	}
	token := mintToken(t, srv, owner, org, "store:write")
	if status, out := rest(t, srv, "POST", "/v1/apps/"+app.GetId()+"/store/releases", token, report("upload", "android", "1.2.0", "100", "internal", "completed")); status != 201 {
		t.Fatalf("report = %d %v", status, out)
	}

	// Saved keys are verified with a read-only call.
	if _, err := storeClient(srv, owner).ConnectStore(ctx, req(&customerv1.ConnectStoreRequest{OrganizationId: org, AppId: app.GetId(), Platform: android,
		Key: &customerv1.ConnectStoreRequest_Play{Play: &customerv1.PlayKey{ServiceAccountJson: storetest.ServiceAccountJSON(t)}}})); err != nil {
		t.Fatal(err)
	}
	if _, err := storeClient(srv, owner).ConnectStore(ctx, req(&customerv1.ConnectStoreRequest{OrganizationId: org, AppId: app.GetId(), Platform: ios,
		Key: &customerv1.ConnectStoreRequest_AppStore{AppStore: f.appStoreKey()}})); err != nil {
		t.Fatal(err)
	}
	for _, p := range []customerv1.Platform{android, ios} {
		connection(t, srv, owner, org, app.GetId(), p, func(c *customerv1.StoreConnection) bool { return c.GetStatus() == "ok" && c.GetLastCheckTime() != nil })
	}
	if f.play.OpenEdits() != 0 {
		t.Fatal("the check left a Play edit open")
	}

	// Promoting to production at 10% waits for an approver, then runs once.
	queue := func(p person, in *customerv1.StoreActionInput) *customerv1.StoreAction {
		t.Helper()
		res, err := storeClient(srv, p).QueueStoreAction(ctx, req(&customerv1.QueueStoreActionRequest{OrganizationId: org, AppId: app.GetId(), Action: in}))
		if err != nil {
			t.Fatal(err)
		}
		return res.Msg.GetData().GetAction()
	}
	promote := queue(manager, &customerv1.StoreActionInput{Platform: android, Op: "promote", Track: "production", VersionCodes: []int64{100},
		UserFraction: 0.1, HasInAppUpdatePriority: true, InAppUpdatePriority: 3})
	if promote.GetState() != "awaiting_approval" || promote.GetRunner() != "worker" {
		t.Fatalf("queued = %v", promote)
	}
	time.Sleep(300 * time.Millisecond)
	if len(f.play.Releases(pkg, "production")) != 0 {
		t.Fatal("the worker ran a production step before its approval")
	}
	if _, err := storeClient(srv, approver).DecideStoreAction(ctx, req(&customerv1.DecideStoreActionRequest{OrganizationId: org, AppId: app.GetId(),
		ActionId: promote.GetId(), ApprovalDigest: promote.GetApprovalDigest(), Approve: true})); err != nil {
		t.Fatal(err)
	}
	if got := storeAction(t, srv, manager, org, app.GetId(), promote.GetId()); got.GetState() != "succeeded" {
		t.Fatalf("promote = %v", got)
	}
	prod := f.play.Releases(pkg, "production")
	if len(prod) != 1 || prod[0].Status != "inProgress" || prod[0].UserFraction != 0.1 || prod[0].InAppUpdatePriority != 3 {
		t.Fatalf("Play production = %+v", prod)
	}
	row := findRelease(storeReleases(t, srv, owner, org, app.GetId()), "production", "100")
	if row == nil || row.GetStatus() != "in_progress" || row.GetRolloutFraction() != 0.1 || row.GetInAppUpdatePriority() != 3 || row.GetSource() != "worker" || row.GetVersion() != "1.2.0" {
		t.Fatalf("production row = %v", row)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'store_release.promote' AND actor_type = 'system' AND target_id = $1", row.GetId()); n != 1 {
		t.Fatalf("promote audited %d times", n)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'store_action.execute' AND outcome = 'success' AND target_id = $1", promote.GetId()); n != 1 {
		t.Fatalf("execute audited %d times", n)
	}

	// A step outside production runs at once; a store refusal fails the action safely.
	beta := queue(manager, &customerv1.StoreActionInput{Platform: android, Op: "promote", Track: "beta", VersionCodes: []int64{100}})
	if beta.GetState() != "approved" || beta.GetApprovalRequired() {
		t.Fatalf("beta queued = %v", beta)
	}
	if got := storeAction(t, srv, manager, org, app.GetId(), beta.GetId()); got.GetState() != "succeeded" || len(f.play.Releases(pkg, "beta")) != 1 {
		t.Fatalf("beta = %v, Play beta %+v", got, f.play.Releases(pkg, "beta"))
	}
	broken := queue(manager, &customerv1.StoreActionInput{Platform: android, Op: "complete", Track: "alpha", VersionCodes: []int64{999}})
	failed := storeAction(t, srv, manager, org, app.GetId(), broken.GetId())
	if failed.GetState() != "failed" || failed.GetResult() == "" || strings.Contains(failed.GetResult(), "PRIVATE") || strings.Contains(failed.GetResult(), storetest.PlayToken) {
		t.Fatalf("failed action = %v", failed)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'store_action.execute' AND outcome = 'failure' AND target_id = $1", broken.GetId()); n != 1 {
		t.Fatalf("failure audited %d times", n)
	}

	// A change made in Play Console shows up after a sync, audited once.
	if err := cli.SetRelease(ctx, pkg, "production", play.Release{VersionCodes: []int64{100}, Status: play.StatusInProgress, UserFraction: 0.5}); err != nil {
		t.Fatal(err)
	}
	if _, err := sc.SyncStore(ctx, req(&customerv1.SyncStoreRequest{OrganizationId: org, AppId: app.GetId(), Platform: android})); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for row = findRelease(storeReleases(t, srv, owner, org, app.GetId()), "production", "100"); row.GetRolloutFraction() != 0.5; row = findRelease(storeReleases(t, srv, owner, org, app.GetId()), "production", "100") {
		if time.Now().After(deadline) {
			t.Fatalf("the sync never read the new share: %v", row)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if row.GetSource() != "sync" || row.GetVersion() != "1.2.0" || f.play.OpenEdits() != 0 {
		t.Fatalf("synced row = %v, open edits %d", row, f.play.OpenEdits())
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'store_release.sync' AND target_id = $1", row.GetId()); n != 1 {
		t.Fatalf("sync audited %d times, want once (only the changed row)", n)
	}

	// iOS: submit with a phased release, then resume the phased release once live.
	asc, err := appstore.New(f.appStore.IssuerID, f.appStore.KeyID, f.appStore.P8, appstore.WithTestServer(f.appStore.URL, f.appStore.Client))
	if err != nil {
		t.Fatal(err)
	}
	ipa := bytes.Repeat([]byte{7}, 1000)
	upload, err := asc.UploadBuild(ctx, appstore.BuildUpload{AppID: ascApp, Version: "2.0.0", BuildNumber: "45", FileName: "App.ipa", File: bytes.NewReader(ipa), Size: int64(len(ipa))}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := asc.WaitForBuild(ctx, upload); err != nil {
		t.Fatal(err)
	}
	approve := func(a *customerv1.StoreAction) *customerv1.StoreAction {
		t.Helper()
		if _, err := storeClient(srv, approver).DecideStoreAction(ctx, req(&customerv1.DecideStoreActionRequest{OrganizationId: org, AppId: app.GetId(),
			ActionId: a.GetId(), ApprovalDigest: a.GetApprovalDigest(), Approve: true})); err != nil {
			t.Fatal(err)
		}
		return storeAction(t, srv, manager, org, app.GetId(), a.GetId())
	}
	if got := approve(queue(manager, &customerv1.StoreActionInput{Platform: ios, Op: "submit", AppVersion: "2.0.0", Build: "45", Phased: true})); got.GetState() != "succeeded" {
		t.Fatalf("submit = %v", got)
	}
	subs := f.appStore.Submissions()
	if len(subs) != 1 || subs[0].State != "WAITING_FOR_REVIEW" {
		t.Fatalf("submissions = %+v", subs)
	}
	v := f.appStore.Version(subs[0].Versions[0])
	if v.VersionString != "2.0.0" || f.appStore.Phased(v.ID) == nil || f.appStore.Phased(v.ID).State != "INACTIVE" {
		t.Fatalf("version %+v, phased %+v", v, f.appStore.Phased(v.ID))
	}
	row = findRelease(storeReleases(t, srv, owner, org, app.GetId()), "app_store", "45")
	if row == nil || row.GetStatus() != "submitted" || row.GetReviewState() != "WAITING_FOR_REVIEW" || row.GetPhasedState() != "inactive" {
		t.Fatalf("submitted row = %v", row)
	}
	f.appStore.SetVersionState(v.ID, "READY_FOR_DISTRIBUTION")
	if got := approve(queue(manager, &customerv1.StoreActionInput{Platform: ios, Op: "resume", AppVersion: "2.0.0"})); got.GetState() != "succeeded" {
		t.Fatalf("resume = %v", got)
	}
	if f.appStore.Phased(v.ID).State != "ACTIVE" {
		t.Fatalf("phased = %+v", f.appStore.Phased(v.ID))
	}
	if _, err := sc.SyncStore(ctx, req(&customerv1.SyncStoreRequest{OrganizationId: org, AppId: app.GetId(), Platform: ios})); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(15 * time.Second)
	for row = findRelease(storeReleases(t, srv, owner, org, app.GetId()), "app_store", "45"); row.GetReviewState() != "READY_FOR_DISTRIBUTION"; row = findRelease(storeReleases(t, srv, owner, org, app.GetId()), "app_store", "45") {
		if time.Now().After(deadline) {
			t.Fatalf("the iOS sync never read the live version: %v", row)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if row.GetStatus() != "in_progress" || row.GetPhasedState() != "active" || row.GetStoreBuildId() == "" {
		t.Fatalf("synced iOS row = %v", row)
	}

	// The worker's audit events go out as signed store webhooks.
	dispatch(t, rcv)
	seen := map[string]bool{}
	for _, r := range rcv.take() {
		rel, _ := r.event.Data["storeRelease"].(map[string]any)
		seen[r.event.Type+" "+rel["track"].(string)+" "+rel["status"].(string)] = true
	}
	for _, want := range []string{"store.promoted production in_progress", "store.promoted beta completed", "store.submitted app_store submitted", "store.synced production in_progress"} {
		if !seen[want] {
			t.Errorf("no %q webhook; got %v", want, seen)
		}
	}

	// A key that can't be verified, and a sealed key copied to another row, end up failing with a safe message.
	other, otherPkg := storeApp(t, srv, owner, org, customerv1.Framework_FRAMEWORK_FLUTTER)
	if _, err := storeClient(srv, owner).ConnectStore(ctx, req(&customerv1.ConnectStoreRequest{OrganizationId: org, AppId: other.GetId(), Platform: android,
		Key: &customerv1.ConnectStoreRequest_Play{Play: &customerv1.PlayKey{ServiceAccountJson: storetest.ServiceAccountJSON(t)}}})); err != nil {
		t.Fatal(err)
	}
	c := connection(t, srv, owner, org, other.GetId(), android, func(c *customerv1.StoreConnection) bool { return c.GetStatus() == "failing" })
	if !strings.Contains(c.GetLastError(), "app not found in Play Console") {
		t.Fatalf("unknown app = %v", c)
	}
	f.appStore.AddApp(otherPkg)
	if _, err := storeClient(srv, owner).ConnectStore(ctx, req(&customerv1.ConnectStoreRequest{OrganizationId: org, AppId: other.GetId(), Platform: ios,
		Key: &customerv1.ConnectStoreRequest_AppStore{AppStore: f.appStoreKey()}})); err != nil {
		t.Fatal(err)
	}
	connection(t, srv, owner, org, other.GetId(), ios, func(c *customerv1.StoreConnection) bool { return c.GetStatus() == "ok" })
	if err := execInTenant(pool(t, ownerURL), uuid.MustParse(org), `UPDATE store_connections SET credential_sealed =
		(SELECT credential_sealed FROM store_connections WHERE app_id = $1 AND platform = 'ios') WHERE app_id = $2 AND platform = 'ios'`, app.GetId(), other.GetId()); err != nil {
		t.Fatal(err)
	}
	if _, err := sc.SyncStore(ctx, req(&customerv1.SyncStoreRequest{OrganizationId: org, AppId: other.GetId(), Platform: ios})); err != nil {
		t.Fatal(err)
	}
	connection(t, srv, owner, org, other.GetId(), ios, func(c *customerv1.StoreConnection) bool {
		return c.GetStatus() == "failing" && strings.Contains(c.GetLastError(), "can't be read")
	})
	_, err = storeClient(srv, approver).SyncStore(ctx, req(&customerv1.SyncStoreRequest{OrganizationId: org, AppId: app.GetId(), Platform: ios}))
	wantCode(t, "an approver syncing", err, connect.CodePermissionDenied)
}
