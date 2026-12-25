//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
	"github.com/sohantalukder/patchpilot/internal/worker"
)

// ev is one device event as the SDK sends it.
func ev(typ, update string, at time.Time, errCode string) map[string]any {
	e := map[string]any{"id": uuid.NewString(), "type": typ, "time": at.Unix()}
	if update != "" {
		e["updateId"] = update
	}
	if errCode != "" {
		e["error"] = errCode
	}
	return e
}

// eventBatch is a batch for s's Android runtime on channel production.
func eventBatch(s *shipped, installation string, events ...map[string]any) map[string]any {
	return map[string]any{"protocol": 1, "organizationId": s.org, "appId": s.app, "platform": "android", "runtimeId": s.runtime,
		"channel": "production", "installationId": installation, "events": events}
}

// postEvents sends a batch and decodes the answer.
func postEvents(t *testing.T, dl *httptest.Server, body any) (int, map[string]any) {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return postRawEvents(t, dl, b)
}

func postRawEvents(t *testing.T, dl *httptest.Server, b []byte) (int, map[string]any) {
	t.Helper()
	res, err := dl.Client().Post(dl.URL+"/v1/events", "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

// recorded asserts a 202 with accepted events.
func recorded(t *testing.T, dl *httptest.Server, body any, want int) {
	t.Helper()
	code, out := postEvents(t, dl, body)
	if code != 202 || out["accepted"] != float64(want) {
		t.Fatalf("events = %d %v, want 202 with %d accepted", code, out, want)
	}
}

func analyticsClient(srv *httptest.Server, p person) customerv1connect.AnalyticsClient {
	return customerv1connect.NewAnalyticsClient(srv.Client(), srv.URL, connect.WithProtoJSON(),
		connect.WithInterceptors(withHeaders(customerOrigin, customerAccount.cookie+"="+p.Token)))
}

// rollup runs the worker's rollup now, as pp_worker, until nothing is dirty.
// A running worker (startWorker) may hold a day it claimed with SKIP LOCKED,
// which Rollup can't see; waiting on those row locks and counting again
// makes sure its recompute has committed before the test reads rollups.
func rollup(t *testing.T) {
	t.Helper()
	ctx, p := context.Background(), pool(t, workerURL)
	for {
		n, err := worker.Rollup(ctx, p, slog.New(slog.NewTextHandler(io.Discard, nil)), "test")
		if err != nil {
			t.Fatalf("rollup: %v", err)
		}
		if n > 0 {
			continue
		}
		var left int
		if err := p.QueryRow(ctx, "SELECT count(*) FROM (SELECT 1 FROM telemetry_dirty_days FOR UPDATE) d").Scan(&left); err != nil {
			t.Fatalf("wait for claimed days: %v", err)
		}
		if left == 0 {
			return
		}
	}
}

// usage returns installations per UTC day and update ("" for the embedded bundle) from GetAppUsage.
func usage(t *testing.T, srv *httptest.Server, p person, s *shipped) (map[string]map[string]int32, *customerv1.GetAppUsageResponse) {
	t.Helper()
	res, err := analyticsClient(srv, p).GetAppUsage(context.Background(), req(&customerv1.GetAppUsageRequest{OrganizationId: s.org, AppId: s.app, Days: 7}))
	if err != nil {
		t.Fatalf("app usage: %v", err)
	}
	out := map[string]map[string]int32{}
	for _, pt := range res.Msg.GetData().GetPoints() {
		if out[pt.GetDay()] == nil {
			out[pt.GetDay()] = map[string]int32{}
		}
		out[pt.GetDay()][pt.GetUpdateId()] += pt.GetInstallations()
	}
	return out, res.Msg
}

// funnel sums an update's funnel over every day and platform.
func funnel(t *testing.T, srv *httptest.Server, p person, s *shipped, update string) *customerv1.FunnelPoint {
	t.Helper()
	res, err := analyticsClient(srv, p).GetUpdateHealth(context.Background(), req(&customerv1.GetUpdateHealthRequest{OrganizationId: s.org, AppId: s.app, UpdateId: update}))
	if err != nil {
		t.Fatalf("update health: %v", err)
	}
	sum := &customerv1.FunnelPoint{}
	for _, pt := range res.Msg.GetData().GetPoints() {
		sum.Downloaded += pt.GetDownloaded()
		sum.DownloadFailed += pt.GetDownloadFailed()
		sum.Started += pt.GetStarted()
		sum.Healthy += pt.GetHealthy()
		sum.RolledBack += pt.GetRolledBack()
	}
	return sum
}

// day is a UTC date as the API writes it.
func day(t time.Time) string { return t.UTC().Format(time.DateOnly) }
