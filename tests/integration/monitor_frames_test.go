//go:build integration

package integration

import (
	"bytes"
	"context"
	"image/jpeg"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// TestMonitorFrames covers phase A5 on the server (ADR-0036 §9, §20;
// monitor-v1 "Frames"): the video setting and who may change it, frames
// slots only with video on, a bundle that fills only a frames slot, the
// worker drawing every frame again and rejecting a bundle that doesn't match
// its record, who reads frames, and the purge.
func TestMonitorFrames(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServer(t)
	owner, viewer := newCustomer(t, "owner"), newCustomer(t, "viewer")
	org := newOrgFor(t, orgClient(srv, owner), "Frames").GetId()
	app := newApp(t, srv, owner, org, slugFor("frm")).GetId()
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	mon := monitoringClient(srv, owner)
	if _, err := mon.SetMonitoring(ctx, req(&customerv1.SetMonitoringRequest{OrganizationId: org, AppId: app, Monitoring: "on"})); err != nil {
		t.Fatal(err)
	}
	installation := "install-" + uuid.NewString()[:8]
	_, ans, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	tok := ans["token"].(string)

	crash := func(typ string, items ...[3]int) string {
		t.Helper()
		id := newV7(t)
		var list []any
		for _, it := range items {
			list = append(list, map[string]any{"t": it[0], "width": it[1], "height": it[2]})
		}
		e := map[string]any{"handled": true, "mechanism": "captured",
			"exceptions": []any{map[string]any{"type": typ, "language": "dart", "frames": []any{map[string]any{"function": "Cart.pay", "file": "package:shop/cart.dart", "inApp": true}}}},
			"frames":     map[string]any{"id": id, "items": list}}
		if c, ans, _ := postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, tok, newV7(t), monitorRecord(t, "error", e))); c != 202 || ans["accepted"] != float64(1) {
			t.Fatalf("records = %d %v", c, ans)
		}
		return id
	}
	off := crash("VideoOffError", [3]int{2000, 20, 40})
	if n := countInOrg(t, org, "SELECT count(*) FROM app_attachments WHERE app_id = $1", app); n != 0 {
		t.Fatalf("%d slots with video off, want 0", n)
	}
	_, err := monitoringClient(srv, viewer).SetVideoCapture(ctx, req(&customerv1.SetVideoCaptureRequest{OrganizationId: org, AppId: app, Enabled: true}))
	wantCode(t, "a viewer turning video on", err, connect.CodePermissionDenied)
	set, err := mon.SetVideoCapture(ctx, req(&customerv1.SetVideoCaptureRequest{OrganizationId: org, AppId: app, Enabled: true}))
	if err != nil || !set.Msg.GetData().GetCaptureVideo() {
		t.Fatalf("SetVideoCapture = %v, %v", set, err)
	}

	// Screenshots on too, so a JPEG sent to a frames slot meets the kind check, not the refusal.
	if _, err := mon.SetScreenshotCapture(ctx, req(&customerv1.SetScreenshotCaptureRequest{OrganizationId: org, AppId: app, Enabled: true})); err != nil {
		t.Fatal(err)
	}
	frames := crash("CartError", [3]int{5000, 20, 40}, [3]int{1000, 30, 30})
	mismatch := crash("MismatchError", [3]int{5000, 20, 40}, [3]int{1000, 30, 30})
	bundle := monitor.JoinFrames([][]byte{testScreenshotJPEG(t, 20, 40), testScreenshotJPEG(t, 30, 30)})
	for name, c := range map[string]struct {
		id, ct string
		body   []byte
		want   int
	}{
		"frames sent as a screenshot": {frames, "image/jpeg", testScreenshotJPEG(t, 20, 40), 404},
		"no slot (video was off)":     {off, monitor.FramesType, bundle, 404},
		"not a bundle":                {frames, monitor.FramesType, []byte("<html>hosted</html>"), 400},
		"over 2 MiB":                  {frames, monitor.FramesType, append(bundle, make([]byte, monitor.MaxFramesBody)...), 413},
	} {
		if got := uploadAttachment(t, in, c.id, tok, c.ct, c.body); got != c.want {
			t.Errorf("%s: upload = %d, want %d", name, got, c.want)
		}
	}
	if got := uploadAttachment(t, in, frames, tok, monitor.FramesType, bundle); got != 202 {
		t.Fatalf("upload = %d, want 202", got)
	}
	short := monitor.JoinFrames([][]byte{testScreenshotJPEG(t, 20, 40)})
	if got := uploadAttachment(t, in, mismatch, tok, monitor.FramesType, short); got != 202 {
		t.Fatalf("upload of one frame for two = %d, want 202 (the worker judges it)", got)
	}
	drain(t)
	storeScreenshots(t)

	ev := func(p person, typ string, sensitive bool) *customerv1.IssueEvent {
		t.Helper()
		list, err := monitoringClient(srv, p).ListIssues(ctx, req(&customerv1.ListIssuesRequest{OrganizationId: org, AppId: app}))
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range list.Msg.GetData().GetIssues() {
			if i.GetType() == typ {
				r, err := monitoringClient(srv, p).ListIssueEvents(ctx, req(&customerv1.ListIssueEventsRequest{OrganizationId: org, AppId: app, Number: i.GetNumber(), IncludeSensitive: sensitive}))
				if err != nil {
					t.Fatal(err)
				}
				return r.Msg.GetData().GetEvents()[0]
			}
		}
		t.Fatalf("no issue %s", typ)
		return nil
	}
	f := ev(owner, "CartError", true).GetFrames()
	if f.GetId() != frames || f.GetState() != "ready" || len(f.GetItems()) != 2 || f.GetItems()[0].GetMsBefore() != 5000 {
		t.Fatalf("frames = %v", f)
	}
	if s := ev(owner, "MismatchError", true).GetFrames().GetState(); s != "rejected" {
		t.Fatalf("mismatched bundle = %s, want rejected", s)
	}
	if ev(viewer, "CartError", false).GetFrames() != nil {
		t.Fatal("a read without include_sensitive shows frames")
	}

	got, err := mon.GetFrames(ctx, req(&customerv1.GetFramesRequest{OrganizationId: org, AppId: app, Id: frames}))
	if err != nil || len(got.Msg.GetData().GetJpegs()) != 2 {
		t.Fatalf("GetFrames = %v, %v", got, err)
	}
	for i, img := range got.Msg.GetData().GetJpegs() {
		if _, err := jpeg.DecodeConfig(bytes.NewReader(img)); err != nil || bytes.Contains(img, []byte("GPS")) {
			t.Fatalf("frame %d is not a clean JPEG: %v", i, err)
		}
	}
	_, err = monitoringClient(srv, viewer).GetFrames(ctx, req(&customerv1.GetFramesRequest{OrganizationId: org, AppId: app, Id: frames}))
	wantCode(t, "a viewer reading frames", err, connect.CodePermissionDenied)
	_, err = mon.GetScreenshot(ctx, req(&customerv1.GetScreenshotRequest{OrganizationId: org, AppId: app, Id: frames}))
	wantCode(t, "reading frames as a screenshot", err, connect.CodeNotFound)

	if _, err := mon.PurgeScreenshots(ctx, req(&customerv1.PurgeScreenshotsRequest{OrganizationId: org, AppId: app})); err != nil {
		t.Fatal(err)
	}
	storeScreenshots(t)
	if _, err := testMonitorStore(t).ReadMonitor(ctx, monitor.AttachmentKey(uuid.MustParse(org), uuid.MustParse(app), uuid.MustParse(frames), monitor.KindFrames), 4<<20); err == nil {
		t.Fatal("the purged frames are still in the bucket")
	}
}
