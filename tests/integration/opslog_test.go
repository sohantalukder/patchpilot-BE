//go:build integration

package integration

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	adminv1 "github.com/sohantalukder/patchpilot/internal/gen/admin/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/admin/v1/adminv1connect"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

// waitRow polls until query returns a row, since the sink writes in the background.
func waitRow(t *testing.T, query string, args []any, dest ...any) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		err := pool(t, ownerURL).QueryRow(context.Background(), query, args...).Scan(dest...)
		if err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no row for %q: %v", query, err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// TestRequestsLogsAndCrashesAreKeptRedacted checks ADR-0022 end to end: an
// RPC's request and response bodies are kept under its request ID with the
// caller and organization, the one-time token secret and the session cookie
// are not; app log lines carry the request ID; a panic is kept with its
// stack; runtime roles can write the logs but not read them.
func TestRequestsLogsAndCrashesAreKeptRedacted(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Logged").GetId()
	res, err := tokenClient(srv, owner).CreateApiToken(ctx, req(&customerv1.CreateApiTokenRequest{OrganizationId: org, Name: "CI", Scopes: []string{"org:read"}, LifetimeDays: 1}))
	if err != nil {
		t.Fatal(err)
	}
	secret := res.Msg.GetData().GetSecret()
	id := res.Header().Get("X-Request-Id")

	var path, actorType, reqBody, respBody, headers string
	var status int
	var actorID, orgID *string
	waitRow(t, `SELECT path, status, actor_type, actor_id::text, org_id::text, request_body, response_body, request_headers::text
		FROM ops.request_logs WHERE request_id = $1`, []any{id}, &path, &status, &actorType, &actorID, &orgID, &reqBody, &respBody, &headers)
	if !strings.HasSuffix(path, "/CreateApiToken") || status != 200 || actorType != "identity" || actorID == nil || *actorID != owner.ID.String() || orgID == nil || *orgID != org {
		t.Fatalf("request log = %s %d %s %v %v", path, status, actorType, actorID, orgID)
	}
	if !strings.Contains(reqBody, `"name":"CI"`) || !strings.Contains(respBody, "prefix") {
		t.Fatalf("bodies not kept: %s / %s", reqBody, respBody)
	}
	for _, leak := range []string{secret, owner.Token} {
		if secret == "" || strings.Contains(reqBody+respBody+headers, leak) {
			t.Fatalf("a secret was kept: %s %s %s", reqBody, respBody, headers)
		}
	}
	if strings.Contains(headers, "Cookie") {
		t.Fatalf("cookie header kept: %s", headers)
	}

	// A panic, through the same router stack every service uses.
	sink := testSink(t, customerURL, "customer-api")
	r := httpx.NewRouter(slog.New(slog.NewTextHandler(io.Discard, nil)), sink)
	r.Get("/boom", func(http.ResponseWriter, *http.Request) { panic("boom: index 3 out of range") })
	boom := httptest.NewServer(r)
	defer boom.Close()
	resp, err := http.Get(boom.URL + "/boom")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	crashID := resp.Header.Get("X-Request-Id")
	if resp.StatusCode != 500 {
		t.Fatalf("panic answered %d", resp.StatusCode)
	}
	var stack, source string
	waitRow(t, "SELECT source, stack FROM ops.crashes WHERE request_id = $1", []any{crashID}, &source, &stack)
	if source != "server" || !strings.Contains(stack, "opslog_test.go") {
		t.Fatalf("crash = %s %q", source, stack)
	}
	var reqStatus int
	waitRow(t, "SELECT status FROM ops.request_logs WHERE request_id = $1", []any{crashID}, &reqStatus)
	if reqStatus != 500 {
		t.Fatalf("panicking request logged with status %d", reqStatus)
	}

	// A browser report through the customer API.
	reportReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/client-errors", strings.NewReader(`{"app":"customer","source":"browser","message":"TypeError: boom in billing","url":"/orgs/o1/billing?x=1","requestId":"`+id+`"}`))
	reportReq.Header.Set("Content-Type", "application/json")
	reportReq.Header.Set("Origin", customerOrigin)
	rep, err := http.DefaultClient.Do(reportReq)
	if err != nil || rep.StatusCode != http.StatusAccepted {
		t.Fatalf("client error report = %v %v", rep, err)
	}
	_ = rep.Body.Close()
	var webService, webURL string
	waitRow(t, "SELECT service, url FROM ops.crashes WHERE request_id = $1 AND source = 'browser'", []any{id}, &webService, &webURL)
	if webService != "customer-web" || webURL != "/orgs/o1/billing" {
		t.Fatalf("browser crash = %s %s", webService, webURL)
	}

	// Staff read it: operations may, support may not; reads are audited.
	staff := staffServer(t, "mfa")
	ops, sam := newStaff(t, "ops-olu"), newStaff(t, "support-sam")
	for p, role := range map[*person]string{&ops: "operations", &sam: "support"} {
		if _, err := pool(t, ownerURL).Exec(ctx, "INSERT INTO staff.role_assignments (identity_id, role) VALUES ($1, $2)", p.ID, role); err != nil {
			t.Fatal(err)
		}
	}
	dc := func(p person) adminv1connect.DebugClient {
		return adminv1connect.NewDebugClient(staff.Client(), staff.URL, connect.WithProtoJSON(), connect.WithInterceptors(withHeaders(staffOrigin, staffAccount.cookie+"="+p.Token)))
	}
	_, err = dc(sam).SearchRequests(ctx, req(&adminv1.SearchRequestsRequest{RequestId: id}))
	wantCode(t, "support searching logs", err, connect.CodePermissionDenied)
	found, err := dc(ops).SearchRequests(ctx, req(&adminv1.SearchRequestsRequest{RequestId: id}))
	if err != nil || len(found.Msg.GetData().GetRequests()) != 1 {
		t.Fatalf("search by request ID = %v, %v", found, err)
	}
	full, err := dc(ops).GetRequest(ctx, req(&adminv1.GetRequestRequest{Id: found.Msg.GetData().GetRequests()[0].GetId()}))
	if err != nil || !strings.Contains(full.Msg.GetData().GetRequestBody(), `"name":"CI"`) || len(full.Msg.GetData().GetCrashes()) != 1 {
		t.Fatalf("request detail = %v, %v; want the body and the browser crash", full, err)
	}
	groups, err := dc(ops).ListCrashGroups(ctx, req(&adminv1.ListCrashGroupsRequest{Days: 1}))
	if err != nil {
		t.Fatal(err)
	}
	var boomGroup string
	for _, g := range groups.Msg.GetData().GetGroups() {
		if strings.Contains(g.GetMessage(), "boom: index") {
			boomGroup = g.GetFingerprint()
		}
	}
	crashes, err := dc(ops).ListCrashes(ctx, req(&adminv1.ListCrashesRequest{Fingerprint: boomGroup}))
	if err != nil || len(crashes.Msg.GetData().GetCrashes()) == 0 || !strings.Contains(crashes.Msg.GetData().GetCrashes()[0].GetStack(), "goroutine") {
		t.Fatalf("crashes in the panic's group = %v, %v", crashes, err)
	}
	var audited int
	if err := pool(t, ownerURL).QueryRow(ctx, "SELECT count(*) FROM staff.audit_events WHERE actor_id = $1 AND action LIKE 'debug.%' AND outcome = 'success'", ops.ID).Scan(&audited); err != nil || audited != 4 {
		t.Fatalf("debug reads audited = %d %v, want 4", audited, err)
	}

	if _, err := pool(t, customerURL).Exec(ctx, "SELECT * FROM ops.request_logs LIMIT 1"); sqlState(err) != insufficientPrivilege {
		t.Fatalf("customer role reading request logs: %v, want permission denied", err)
	}
	if _, err := pool(t, deliveryURL).Exec(ctx, "SELECT * FROM ops.crashes LIMIT 1"); sqlState(err) != insufficientPrivilege {
		t.Fatalf("delivery role reading crashes: %v, want permission denied", err)
	}
}
