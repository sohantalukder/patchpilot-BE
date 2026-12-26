//go:build integration

package integration

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/storerelease"
	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/storeapi/storetest"
)

// TestStoreAccessAndSavedKeys covers P10.1 slice 2 (ADR-0031) for an app
// that isn't React Native: who reads and reports store releases (roles and
// token scopes, refusals audited), who saves a store key, and that a saved
// key is sealed and never comes back from any API or the request log.
func TestStoreAccessAndSavedKeys(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	owner, admin, manager, dev, viewer, stranger := newCustomer(t, "owner"), newCustomer(t, "admin"), newCustomer(t, "manager"),
		newCustomer(t, "dev"), newCustomer(t, "viewer"), newCustomer(t, "stranger")
	org := newOrgFor(t, orgClient(srv, owner), "Store access").GetId()
	join(t, srv, owner, org, admin, customerv1.Role_ROLE_ADMIN)
	join(t, srv, owner, org, manager, customerv1.Role_ROLE_RELEASE_MANAGER)
	join(t, srv, owner, org, dev, customerv1.Role_ROLE_DEVELOPER)
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	newOrgFor(t, orgClient(srv, stranger), "Elsewhere")
	app, _ := storeApp(t, srv, owner, org, customerv1.Framework_FRAMEWORK_FLUTTER)
	base := "/v1/apps/" + app.GetId() + "/store"
	readToken := mintToken(t, srv, owner, org, "store:read")
	writeToken := mintToken(t, srv, owner, org, "store:read", "store:write")
	appsToken := mintToken(t, srv, owner, org, "apps:read")

	// The CLI reports; reading needs store:read, reporting store:write.
	up := report("upload", "android", "1.2.0", "120", "internal", "completed")
	if code, _ := rest(t, srv, "POST", base+"/releases", readToken, up); code != 403 {
		t.Fatalf("report with store:read = %d, want 403", code)
	}
	if code, _ := rest(t, srv, "POST", base+"/releases", appsToken, up); code != 403 {
		t.Fatalf("report with apps:read = %d, want 403", code)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'store_release.upload' AND outcome = 'denied' AND actor_type = 'api_token'"); n != 2 {
		t.Fatalf("denied reports audited %d times, want 2", n)
	}
	code, rel := rest(t, srv, "POST", base+"/releases", writeToken, up)
	if code != 201 || rel["track"] != "internal" || rel["status"] != "completed" || rel["source"] != "cli" || rel["version"] != "1.2.0" {
		t.Fatalf("report = %d %v", code, rel)
	}
	bad := report("upload", "android", "1.2.0", "120", "internal", "live")
	if code, body := rest(t, srv, "POST", base+"/releases", writeToken, bad); code != 400 || !strings.Contains(body["detail"].(string), "status") {
		t.Fatalf("unknown status = %d %v", code, body)
	}
	ios := report("upload", "ios", "1.2.0", "45", "beta", "processing")
	if code, _ := rest(t, srv, "POST", base+"/releases", writeToken, ios); code != 400 {
		t.Fatalf("an iOS row on a Play track = %d, want 400", code)
	}
	if code, list := rest(t, srv, "GET", base+"/releases", readToken, nil); code != 200 || len(list["releases"].([]any)) != 1 {
		t.Fatalf("list = %d %v", code, list)
	}
	if code, _ := rest(t, srv, "GET", base+"/releases", appsToken, nil); code != 403 {
		t.Fatalf("list with apps:read = %d, want 403", code)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'store_release.upload' AND outcome = 'success' AND target_id = $1", rel["id"]); n != 1 {
		t.Fatalf("upload audited %d times", n)
	}
	if got := storeReleases(t, srv, viewer, org, app.GetId()); len(got) != 1 || got[0].GetId() != rel["id"] {
		t.Fatalf("viewer list = %v", got)
	}
	_, err := storeClient(srv, stranger).ListStoreReleases(ctx, req(&customerv1.ListStoreReleasesRequest{OrganizationId: org, AppId: app.GetId()}))
	wantCode(t, "another organization's owner listing releases", err, connect.CodeNotFound)

	// Saving a key: owners and admins only; the key is checked offline first.
	sa := storetest.ServiceAccountJSON(t)
	save := func(p person, platform customerv1.Platform, play []byte, appStore *customerv1.AppStoreKey) (*connect.Response[customerv1.ConnectStoreResponse], error) {
		m := &customerv1.ConnectStoreRequest{OrganizationId: org, AppId: app.GetId(), Platform: platform}
		if play != nil {
			m.Key = &customerv1.ConnectStoreRequest_Play{Play: &customerv1.PlayKey{ServiceAccountJson: play}}
		}
		if appStore != nil {
			m.Key = &customerv1.ConnectStoreRequest_AppStore{AppStore: appStore}
		}
		return storeClient(srv, p).ConnectStore(ctx, req(m))
	}
	for _, p := range []person{dev, manager} {
		_, err = save(p, customerv1.Platform_PLATFORM_ANDROID, sa, nil)
		wantCode(t, "a non-admin saving a key", err, connect.CodePermissionDenied)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'store_connection.connect' AND outcome = 'denied'"); n != 2 {
		t.Fatalf("denied connects audited %d times, want 2", n)
	}
	p8, _ := storetest.P8(t)
	_, err = save(admin, customerv1.Platform_PLATFORM_ANDROID, p8, nil)
	wantCode(t, "a .p8 as a Play key", err, connect.CodeInvalidArgument)
	_, err = save(admin, customerv1.Platform_PLATFORM_IOS, sa, nil)
	wantCode(t, "a Play key for iOS", err, connect.CodeInvalidArgument)
	if err != nil && strings.Contains(err.Error(), "PRIVATE KEY") {
		t.Fatalf("the error quotes the key: %v", err)
	}

	res, err := save(admin, customerv1.Platform_PLATFORM_ANDROID, sa, nil)
	if err != nil {
		t.Fatal(err)
	}
	c := res.Msg.GetData().GetConnection()
	if c.GetCredentialHint() != "publisher@fake-project.iam.gserviceaccount.com" || c.GetStatus() != "unchecked" || !c.GetProductionApproval() || c.GetKind() != "google_play" {
		t.Fatalf("connected = %v", c)
	}
	keyBody := keyMaterial(t, sa)
	for what, s := range map[string]string{"connect response": res.Msg.String(), "list": listConnections(t, srv, owner, org, app.GetId())} {
		if strings.Contains(s, "PRIVATE KEY") || strings.Contains(s, keyBody) || strings.Contains(s, base64.StdEncoding.EncodeToString(sa)[:40]) {
			t.Fatalf("the %s shows the key", what)
		}
	}
	var logged string
	waitRow(t, "SELECT coalesce(request_body, '') || coalesce(response_body, '') FROM ops.request_logs WHERE request_id = $1", []any{res.Header().Get("X-Request-Id")}, &logged)
	if strings.Contains(logged, keyBody) || strings.Contains(logged, base64.StdEncoding.EncodeToString(sa)[:40]) || strings.Contains(logged, "PRIVATE") {
		t.Fatal("the request log kept the store key")
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM store_connections WHERE position(convert_to($1, 'UTF8') IN credential_sealed) > 0", keyBody); n != 0 {
		t.Fatal("the key is stored in clear")
	}
	if err := execInTenant(pool(t, customerURL), uuid.MustParse(org), "SELECT credential_sealed FROM store_connections"); sqlState(err) != insufficientPrivilege {
		t.Fatalf("customer-api reading a sealed key: %v, want permission denied", err)
	}
	if _, err := save(owner, customerv1.Platform_PLATFORM_ANDROID, sa, nil); err != nil {
		t.Fatal(err)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action IN ('store_connection.connect', 'store_connection.replace') AND outcome = 'success'"); n != 2 {
		t.Fatalf("connect and replace audited %d times, want 2", n)
	}

	// The production approval rule is the owner's; removing a key keeps it.
	setApproval := func(p person, on bool) error {
		_, err := storeClient(srv, p).SetStoreProductionApproval(ctx, req(&customerv1.SetStoreProductionApprovalRequest{
			OrganizationId: org, AppId: app.GetId(), Platform: customerv1.Platform_PLATFORM_ANDROID, Required: on}))
		return err
	}
	wantCode(t, "an admin turning approval off", setApproval(admin, false), connect.CodePermissionDenied)
	if err := setApproval(owner, false); err != nil {
		t.Fatal(err)
	}
	_, err = storeClient(srv, manager).DisconnectStore(ctx, req(&customerv1.DisconnectStoreRequest{OrganizationId: org, AppId: app.GetId(), Platform: customerv1.Platform_PLATFORM_ANDROID}))
	wantCode(t, "a release manager removing the key", err, connect.CodePermissionDenied)
	gone, err := storeClient(srv, admin).DisconnectStore(ctx, req(&customerv1.DisconnectStoreRequest{OrganizationId: org, AppId: app.GetId(), Platform: customerv1.Platform_PLATFORM_ANDROID}))
	if err != nil || gone.Msg.GetData().GetConnection().GetStatus() != "none" || gone.Msg.GetData().GetConnection().GetCredentialHint() != "" || gone.Msg.GetData().GetConnection().GetProductionApproval() {
		t.Fatalf("disconnected = %v %v", gone, err)
	}
	_, err = storeClient(srv, admin).DisconnectStore(ctx, req(&customerv1.DisconnectStoreRequest{OrganizationId: org, AppId: app.GetId(), Platform: customerv1.Platform_PLATFORM_ANDROID}))
	wantCode(t, "removing a key twice", err, connect.CodeNotFound)
	_, err = storeClient(srv, manager).SyncStore(ctx, req(&customerv1.SyncStoreRequest{OrganizationId: org, AppId: app.GetId(), Platform: customerv1.Platform_PLATFORM_ANDROID}))
	wantCode(t, "a sync without a saved key", err, connect.CodeFailedPrecondition)
	_, err = storeClient(srv, manager).QueueStoreAction(ctx, req(&customerv1.QueueStoreActionRequest{OrganizationId: org, AppId: app.GetId(),
		Action: &customerv1.StoreActionInput{Platform: customerv1.Platform_PLATFORM_ANDROID, Op: "complete", Track: "beta", VersionCodes: []int64{120}}}))
	wantCode(t, "an action without a saved key", err, connect.CodeFailedPrecondition)
	_, err = storeClient(srv, viewer).QueueStoreAction(ctx, req(&customerv1.QueueStoreActionRequest{OrganizationId: org, AppId: app.GetId(),
		Action: &customerv1.StoreActionInput{Platform: customerv1.Platform_PLATFORM_ANDROID, Op: "complete", Track: "beta", VersionCodes: []int64{120}}}))
	wantCode(t, "a viewer queueing an action", err, connect.CodePermissionDenied)

	// A server without STORE_CREDENTIAL_KEY can't save keys or queue
	// actions; everything the CLI does still works (above).
	off := tenancy.NewService(pool(t, customerURL), nil, nil, nil)
	if _, err := off.ConnectStore(ctx, owner.ID, uuid.MustParse(org), uuid.MustParse(app.GetId()), "android", tenancy.StoreKey{PlayServiceAccount: sa}); !errors.Is(err, tenancy.ErrStoreKeysOff) {
		t.Fatalf("connect without a key = %v", err)
	}
	if _, err := off.QueueStoreAction(ctx, owner.ID, uuid.MustParse(org), uuid.MustParse(app.GetId()), storerelease.Action{}); !errors.Is(err, tenancy.ErrStoreKeysOff) {
		t.Fatalf("queue without a key = %v", err)
	}
}

// listConnections is the dashboard's connection list as text.
func listConnections(t *testing.T, srv *httptest.Server, p person, org, app string) string {
	t.Helper()
	res, err := storeClient(srv, p).ListStoreConnections(context.Background(), req(&customerv1.ListStoreConnectionsRequest{OrganizationId: org, AppId: app}))
	if err != nil || !res.Msg.GetData().GetKeysEnabled() || len(res.Msg.GetData().GetConnections()) != 2 {
		t.Fatalf("connections = %v %v", res, err)
	}
	return res.Msg.String()
}

// keyMaterial is a line from the middle of a service account key's private key.
func keyMaterial(t *testing.T, sa []byte) string {
	t.Helper()
	s := string(sa)
	i := strings.Index(s, "PRIVATE KEY-----")
	if i < 0 || len(s) < i+120 {
		t.Fatal("no private key in the service account key")
	}
	return s[i+60 : i+100]
}
