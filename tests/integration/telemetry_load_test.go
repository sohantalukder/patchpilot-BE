//go:build integration

package integration

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/worker"
)

// TestTelemetryUnderLoad is the P7.4 load test on the local stack: 50
// installations send 8 full batches each in parallel and resend 2 of them,
// a noisy installation in another tenant floods its limit, some events
// arrive late, one installation is deleted, and a rollup that fails partway
// is recovered. The counts afterwards must be exact.
func TestTelemetryUnderLoad(t *testing.T) {
	ctx := context.Background()
	srv, dl := customerServer(t), deliveryServer(t)
	startWorker(t)
	owner, noisyOwner := newCustomer(t, "owner"), newCustomer(t, "noisy")
	org := newOrgFor(t, orgClient(srv, owner), "Load").GetId()
	noisyOrg := newOrgFor(t, orgClient(srv, noisyOwner), "Noisy").GetId()
	s := shipApp(t, srv, owner, org, newTrust(t), 1)
	noisy := shipApp(t, srv, noisyOwner, noisyOrg, newTrust(t), 1)

	const installs, batches, perBatch = 50, 8, 100
	now := time.Now().UTC()
	late := now.AddDate(0, 0, -2)
	sent := make([][]map[string]any, installs)
	for i := range installs {
		for b := range batches {
			events := make([]map[string]any, perBatch)
			at := now.Add(-time.Duration(b) * time.Minute)
			if b == 0 && i%5 == 0 {
				at = late // every fifth installation also reports two days late
			}
			events[0] = ev("session_start", s.update, at, "")
			for k := 1; k < perBatch; k++ {
				events[k] = ev("update_download_failed", s.update, at, "network")
			}
			sent[i] = append(sent[i], eventBatch(s, fmt.Sprintf("load-%04d", i), events...))
		}
	}

	var accepted, refused atomic.Int64
	start := time.Now()
	var wg sync.WaitGroup
	for i := range installs {
		wg.Go(func() {
			for b := range batches + 2 {
				code, out := postEvents(t, dl, sent[i][b%batches]) // the last two resend batches 0 and 1
				if code != 202 {
					refused.Add(1)
					continue
				}
				accepted.Add(int64(out["accepted"].(float64)))
			}
		})
	}
	// The noisy tenant floods one installation while the others run.
	var noisy429 atomic.Int64
	wg.Go(func() {
		for range 30 {
			if code, _ := postEvents(t, dl, eventBatch(noisy, "noisy-0001", ev("session_start", "", now, ""))); code == 429 {
				noisy429.Add(1)
			}
		}
	})
	wg.Wait()
	elapsed := time.Since(start)
	t.Logf("load: %d requests, %d events stored in %v (%.0f events/s), %d refused, noisy installation limited %d times",
		installs*(batches+2)+30, accepted.Load(), elapsed.Round(time.Millisecond), float64(accepted.Load())/elapsed.Seconds(), refused.Load(), noisy429.Load())

	if refused.Load() != 0 {
		t.Fatalf("%d batches refused; every installation stayed within its limit", refused.Load())
	}
	if want := int64(installs * batches * perBatch); accepted.Load() != want {
		t.Fatalf("accepted %d events, want %d: resent batches must store nothing", accepted.Load(), want)
	}
	if noisy429.Load() != 20 {
		t.Fatalf("noisy installation limited %d times, want 20 of 30", noisy429.Load())
	}

	// Recovery: a rollup that fails reports it, and the next one still gives exact counts. (Workers started by
	// other tests run the periodic rollup too, so the dirty-day table itself is not asserted here.)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := worker.Rollup(cancelled, pool(t, workerURL), slog.New(slog.NewTextHandler(io.Discard, nil)), "cancelled"); err == nil {
		t.Fatal("a cancelled rollup reported success")
	}
	rollup(t)

	got, _ := usage(t, srv, owner, s)
	if got[day(now)][s.update] != installs || got[day(late)][s.update] != installs/5 {
		t.Fatalf("usage = %v, want %d today and %d on the late day", got, installs, installs/5)
	}
	if f := funnel(t, srv, owner, s, s.update); f.GetDownloadFailed() != installs+installs/5 {
		t.Fatalf("failed-download installations = %d, want %d (once per installation per day)", f.GetDownloadFailed(), installs+installs/5)
	}

	// Privacy deletion under load data: one installation's 800 events go and the days are recomputed.
	res, err := analyticsClient(srv, owner).DeleteInstallationData(ctx, req(&customerv1.DeleteInstallationDataRequest{OrganizationId: org, AppId: s.app, InstallationId: "load-0000"}))
	if err != nil || res.Msg.GetData().GetDeletedEvents() != batches*perBatch {
		t.Fatalf("delete = %v %v, want %d events", res, err, batches*perBatch)
	}
	rollup(t)
	if after, _ := usage(t, srv, owner, s); after[day(now)][s.update] != installs-1 || after[day(late)][s.update] != installs/5-1 {
		t.Fatalf("usage after deletion = %v", after)
	}
	if n := countInOrg(t, noisyOrg, "SELECT count(*) FROM device_events WHERE app_id = $1", noisy.app); n != 10 {
		t.Fatalf("noisy tenant stored %d events, want its 10 allowed batches", n)
	}
}
