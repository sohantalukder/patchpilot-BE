//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/domain/monitor/intake"
	"github.com/sohantalukder/patchpilot/internal/platform/db"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/opslog"
	"github.com/sohantalukder/patchpilot/internal/platform/ratelimit"
	transport "github.com/sohantalukder/patchpilot/internal/transport/ingest"
)

const testMonitorKey = "monitor-key-local-dev-only-000000000001"

// ingestServer serves ingest-api as pp_ingest_api with a full-body request log
// sink, so a test can prove bodies never reach it.
func ingestServer(t *testing.T) *httptest.Server {
	t.Helper()
	return ingestServerWith(t, nil)
}

// ingestServerWith serves ingest with a country lookup for error batches (ADR-0051 §5).
func ingestServerWith(t *testing.T, countries transport.CountryLookup) *httptest.Server {
	t.Helper()
	p := pool(t, ingestURL)
	sink := testSink(t, ingestURL, "ingest-api")
	log := slog.New(opslog.Tee(slog.NewTextHandler(io.Discard, nil), sink, httpx.RequestID))
	r := httpx.NewRouter(log, sink)
	keys := monitor.NewKeys([]byte(testMonitorKey))
	transport.Mount(r, transport.Deps{Health: httpx.Health{Log: log, Ready: p}, Monitor: intake.NewService(p, keys), Keys: keys,
		Limits:  ratelimit.Fallback{Primary: testLimits(t), Local: ratelimit.NewLocal()},
		Records: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "records"}, []string{"result"}), Countries: countries})
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv
}

func postMonitor(t *testing.T, srv *httptest.Server, path string, body any) (int, map[string]any, string) {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	res, err := srv.Client().Post(srv.URL+path, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out, res.Header.Get("X-Request-Id")
}

func monitorConfig(org, app, installation, appVersion, token string) map[string]any {
	c := map[string]any{"protocol": 1, "organizationId": org, "appId": app, "platform": "android", "installationId": installation,
		"sdk": map[string]any{"name": "flutter", "version": "0.1.0"}, "appVersion": appVersion, "appBuild": "1", "osVersion": "15"}
	if token != "" {
		c["token"] = token
	}
	return c
}

func newV7(t *testing.T) string {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	return id.String()
}

// monitorBatch is a batch for one foreground session of app version 4.2.0.
func monitorBatch(t *testing.T, org, app, installation, token, session string, records ...map[string]any) map[string]any {
	now := time.Now().UnixMilli()
	b := map[string]any{"protocol": 1, "batchId": newV7(t), "organizationId": org, "appId": app, "platform": "android",
		"installationId": installation, "sdk": map[string]any{"name": "flutter", "version": "0.1.0"}, "sentAt": now,
		"device": map[string]any{"osVersion": "15", "model": "Pixel 8", "unknown": "dropped"},
		"sessions": []any{map[string]any{"id": session, "startedAt": now - 60_000, "foreground": true, "channel": "production",
			"code": map[string]any{"appVersion": "4.2.0", "appBuild": "412"}}},
		"dropped": map[string]any{"queueFull": 3}, "records": records}
	if token != "" {
		b["token"] = token
	}
	return b
}

func monitorRecord(t *testing.T, kind string, fields map[string]any) map[string]any {
	r := map[string]any{"id": newV7(t), "kind": kind, "time": time.Now().Add(-time.Second).UnixMilli(), "session": 0}
	for k, v := range fields {
		r[k] = v
	}
	return r
}

func turnMonitoringOn(t *testing.T, org, app string) {
	t.Helper()
	ownerExec(t, org, "INSERT INTO app_monitoring_settings (org_id, app_id, monitoring, capture_taps) VALUES ($1, $2, 'on', false)", org, app)
}

func ownerExec(t *testing.T, org, query string, args ...any) {
	t.Helper()
	ctx := context.Background()
	if err := db.InTenantTx(ctx, pool(t, ownerURL), uuid.MustParse(org), func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, query, args...)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func wantCounts(t *testing.T, got map[string]any, accepted, duplicate, invalid, refused int, monitoring string) {
	t.Helper()
	want := map[string]any{"accepted": float64(accepted), "duplicate": float64(duplicate), "invalid": float64(invalid), "refused": float64(refused), "monitoring": monitoring}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("answer = %v, want %v", got, want)
		}
	}
}

// TestMonitorIngest covers phase A1's ingest (ADR-0036, monitor-v1): config
// answers and tokens, per-record outcomes, replay, cross-tenant targets,
// session status rules, limits, and that bodies stay out of the request log.
func TestMonitorIngest(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServer(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Monitored").GetId()
	app := newApp(t, srv, owner, org, slugFor("mon")).GetId()
	other := newOrgFor(t, orgClient(srv, owner), "Stranger").GetId()
	installation := "install-" + uuid.NewString()[:8]

	// An unknown app is paused with no token and a short expiry; never off.
	code, ans, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, uuid.NewString(), installation, "4.2.0", ""))
	if code != 200 || ans["monitoring"] != "paused" || ans["token"] != nil || ans["expiresAt"].(float64) > float64(time.Now().Add(61*time.Minute).UnixMilli()) {
		t.Fatalf("unknown app config = %d %v", code, ans)
	}
	// A known app is paused until the customer turns monitoring on.
	if _, ans, _ = postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", "")); ans["monitoring"] != "paused" {
		t.Fatalf("app without settings = %v, want paused", ans)
	}
	session := newV7(t)
	_, ans, _ = postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, "", session, monitorRecord(t, "log", map[string]any{"severity": "info", "body": "hi"})))
	wantCounts(t, ans, 0, 0, 0, 1, "paused")

	turnMonitoringOn(t, org, app)
	code, ans, _ = postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	token, _ := ans["token"].(string)
	if code != 200 || ans["monitoring"] != "on" || !strings.HasPrefix(token, "ppmt_") {
		t.Fatalf("config = %d %v", code, ans)
	}
	ownerExec(t, org, "INSERT INTO app_monitoring_stops (org_id, app_id, dimension, value, monitoring) VALUES ($1, $2, 'app_version', '9.9.9', 'off')", org, app)
	if _, ans, _ = postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "9.9.9", token)); ans["monitoring"] != "off" {
		t.Fatalf("stopped app version = %v, want off", ans)
	}

	secret := "card 4111 1111 1111 1111 for jane@example.com"
	batch := monitorBatch(t, org, app, installation, token, session,
		monitorRecord(t, "log", map[string]any{"severity": "warning", "body": secret, "attributes": map[string]any{"authToken": "abc", "cart": "c-1"}}),
		monitorRecord(t, "error", map[string]any{"handled": false, "mechanism": "dartFlutter", "user": map[string]any{"id": "u-4821"},
			"location": map[string]any{"lat": 23.8, "lon": 90.4},
			"steps":    []any{map[string]any{"time": time.Now().Add(-2 * time.Second).UnixMilli(), "type": "tap", "target": "Pay"}},
			"exceptions": []any{map[string]any{"type": "StateError", "message": secret, "language": "dart",
				"frames": []any{map[string]any{"function": "CartPage.build", "file": "package:shop/cart.dart", "line": 12, "inApp": true}}}}}),
		monitorRecord(t, "session", map[string]any{"status": "started"}),
		monitorRecord(t, "log", map[string]any{"severity": "fatal", "body": "x"}),
	)
	code, ans, reqID := postMonitor(t, in, "/v1/monitor/records", batch)
	if code != 202 {
		t.Fatalf("records = %d %v", code, ans)
	}
	wantCounts(t, ans, 3, 0, 1, 0, "on")
	_, ans, _ = postMonitor(t, in, "/v1/monitor/records", batch)
	wantCounts(t, ans, 0, 3, 1, 0, "on")

	if n := countInOrg(t, org, "SELECT count(*) FROM app_log_records WHERE app_id = $1 AND verified AND retention_days = 90 AND body = 'card [card] for [email]' AND attributes->>'authToken' = '[redacted]' AND device ? 'unknown' = false", app); n != 1 {
		t.Fatalf("%d redacted, verified log rows, want 1", n)
	}
	var rec string
	if err := db.InTenantTx(ctx, pool(t, ownerURL), uuid.MustParse(org), func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT record::text FROM app_error_inbox WHERE app_id = $1", app).Scan(&rec)
	}); err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"4111", "jane@", "u-4821", "lat", `"tap"`} {
		if strings.Contains(rec, leak) {
			t.Fatalf("inbox record holds %q: %s", leak, rec)
		}
	}
	if !strings.Contains(rec, "idHash") {
		t.Fatalf("inbox record has no hashed user: %s", rec)
	}
	if n := countInOrg(t, org, "SELECT n FROM monitor_ingest_daily WHERE app_id = $1 AND kind = 'dropped' AND outcome = 'queueFull'", app); n != 3 {
		t.Fatalf("dropped queueFull = %d, want 3 once though the batch came twice", n)
	}

	// Session status only moves up: crashed replaces started, ok doesn't replace crashed.
	for _, status := range []string{"crashed", "ok"} {
		_, ans, _ = postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, token, session, monitorRecord(t, "session", map[string]any{"status": status})))
		wantCounts(t, ans, 1, 0, 0, 0, "on")
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM app_sessions WHERE app_id = $1 AND id = $2 AND status = 'crashed' AND verified", app, session); n != 1 {
		t.Fatal("session is not crashed and verified")
	}

	// A token for another installation leaves records unverified.
	stranger := "install-" + uuid.NewString()[:8]
	_, ans, _ = postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, stranger, token, newV7(t), monitorRecord(t, "log", map[string]any{"severity": "info", "body": "unverified"})))
	wantCounts(t, ans, 1, 0, 0, 0, "on")
	if n := countInOrg(t, org, "SELECT count(*) FROM app_log_records WHERE app_id = $1 AND body = 'unverified' AND NOT verified", app); n != 1 {
		t.Fatal("a borrowed token verified another installation's records")
	}

	// Another organization's ID with this app stores nothing and answers paused.
	_, ans, _ = postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, other, app, installation, "", newV7(t), monitorRecord(t, "log", map[string]any{"severity": "info", "body": "cross"})))
	wantCounts(t, ans, 0, 0, 0, 1, "paused")
	if n := countInOrg(t, other, "SELECT count(*) FROM app_log_records"); n != 0 {
		t.Fatalf("cross-tenant batch stored %d rows", n)
	}

	// Batch-level problems are 400; an oversized body is 413.
	bad := monitorBatch(t, org, app, installation, token, session, monitorRecord(t, "log", map[string]any{"severity": "info", "body": "x"}))
	bad["protocol"] = 2
	if code, _, _ = postMonitor(t, in, "/v1/monitor/records", bad); code != 400 {
		t.Fatalf("unknown protocol = %d, want 400", code)
	}
	if code, _, _ = postMonitor(t, in, "/v1/monitor/records", map[string]any{"pad": strings.Repeat("x", monitor.MaxRecordsBody)}); code != 413 {
		t.Fatalf("oversized body = %d, want 413", code)
	}

	// Config is limited per installation.
	limited := "install-" + uuid.NewString()[:8]
	for i := int64(0); i <= transport.ConfigInstallLimit.Limit; i++ {
		code, _, _ = postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, limited, "4.2.0", ""))
	}
	if code != 429 {
		t.Fatalf("config past the installation limit = %d, want 429", code)
	}

	// The request log keeps the call, never its body.
	var reqBody, respBody string
	waitRow(t, "SELECT request_body, response_body FROM ops.request_logs WHERE request_id = $1", []any{reqID}, &reqBody, &respBody)
	if reqBody != "" || respBody != "" {
		t.Fatalf("request log kept a monitor body: %v %v", reqBody, respBody)
	}

	// The daily cap (Free: 10,000) refuses logs past their share first and keeps the rest for errors and sessions.
	free := newFreeOrgFor(t, orgClient(srv, owner), "Capped").GetId()
	capped := newApp(t, srv, owner, free, slugFor("cap")).GetId()
	turnMonitoringOn(t, free, capped)
	used := func(n int) {
		ownerExec(t, free, `INSERT INTO monitor_ingest_daily (org_id, app_id, day, kind, outcome, n) VALUES ($1, $2, (now() AT TIME ZONE 'UTC')::date, 'log', 'accepted', $3)
			ON CONFLICT (org_id, app_id, day, kind, outcome) DO UPDATE SET n = EXCLUDED.n`, free, capped, n)
	}
	errorRecord := func() map[string]any {
		return monitorRecord(t, "error", map[string]any{"handled": true, "mechanism": "captured",
			"exceptions": []any{map[string]any{"type": "E", "language": "dart", "frames": []any{map[string]any{"function": "f"}}}}})
	}
	used(8_000)
	_, ans, _ = postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, free, capped, installation, "", newV7(t),
		monitorRecord(t, "log", map[string]any{"severity": "info", "body": "over the log share"}), errorRecord()))
	wantCounts(t, ans, 1, 0, 0, 1, "on")
	used(10_000)
	_, ans, _ = postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, free, capped, installation, "", newV7(t), errorRecord()))
	wantCounts(t, ans, 0, 0, 0, 1, "on")
	if n := countInOrg(t, free, "SELECT n FROM monitor_ingest_daily WHERE app_id = $1 AND kind = 'error' AND outcome = 'refused'", capped); n != 1 {
		t.Fatalf("refused errors counted %d, want 1", n)
	}

	// Day partitions have forced RLS and no grants: runtime roles reach rows only through the parent.
	var exposed int
	if err := pool(t, ownerURL).QueryRow(ctx, `SELECT count(*) FROM pg_class c WHERE c.relispartition AND c.relkind IN ('r', 'p')
		AND c.relname ~ '^(app_log_records|app_sessions|monitor_record_ids)_'
		AND (NOT c.relforcerowsecurity OR has_table_privilege('pp_ingest_api', c.oid, 'SELECT, INSERT')
		     OR has_table_privilege('pp_customer_api', c.oid, 'SELECT') OR has_table_privilege('pp_admin_api', c.oid, 'SELECT'))`).Scan(&exposed); err != nil {
		t.Fatal(err)
	}
	if exposed != 0 {
		t.Fatalf("%d day partitions lack forced RLS or carry a runtime grant", exposed)
	}

	// Staff have no path to monitoring data.
	for _, table := range []string{"app_log_records", "app_error_inbox", "app_sessions", "app_monitoring_settings", "monitor_ingest_daily"} {
		if _, err := pool(t, adminURL).Exec(ctx, fmt.Sprintf("SELECT 1 FROM %s LIMIT 1", table)); sqlState(err) != insufficientPrivilege {
			t.Fatalf("pp_admin_api reading %s: %v, want permission denied", table, err)
		}
	}
}

// The partitions gauge reads only the catalogs, so it works as pp_ingest_api,
// and make integration has run migrate partitions, so every table is 14 days ahead.
func TestMonitorPartitionGauge(t *testing.T) {
	reg := prometheus.NewRegistry()
	reg.MustRegister(monitor.PartitionCollector(pool(t, ingestURL)))
	families, err := reg.Gather()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]float64{}
	for _, f := range families {
		for _, m := range f.GetMetric() {
			got[m.GetLabel()[0].GetValue()] = m.GetGauge().GetValue()
		}
	}
	if len(got) != len(monitor.PartitionedByDay) {
		t.Fatalf("gauge has %v, want every table in %v", got, monitor.PartitionedByDay)
	}
	for table, days := range got {
		if days != 14 {
			t.Errorf("%s: %v days ahead, want 14", table, days)
		}
	}
}
