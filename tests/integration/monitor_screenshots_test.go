//go:build integration

package integration

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/worker"
)

// testScreenshotJPEG is a w×h JPEG with a comment segment standing in for metadata a device might leave in.
func testScreenshotJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, w, h)), nil); err != nil {
		t.Fatal(err)
	}
	raw := b.Bytes()
	marker := "GPS 51.5,-0.1"
	seg := append([]byte{0xFF, 0xFE, 0, byte(len(marker) + 2)}, marker...)
	return append(append(append([]byte{}, raw[:2]...), seg...), raw[2:]...)
}

func uploadScreenshot(t *testing.T, in *httptest.Server, id, token string, body []byte) int {
	t.Helper()
	return uploadAttachment(t, in, id, token, "image/jpeg", body)
}

func uploadAttachment(t *testing.T, in *httptest.Server, id, token, contentType string, body []byte) int {
	t.Helper()
	r, err := http.NewRequest("POST", in.URL+"/v1/monitor/attachments/"+id, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Content-Type", contentType)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := in.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, res.Body)
	res.Body.Close()
	return res.StatusCode
}

func storeScreenshots(t *testing.T) {
	t.Helper()
	if _, err := worker.StoreScreenshots(context.Background(), pool(t, workerURL), testMonitorStore(t), slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
}

// TestMonitorScreenshots covers phase A4 on the server (ADR-0036 §20, §21,
// §24; monitor-v1 "Screenshots"): the capture setting and who may change
// it, slots only for verified errors of apps with screenshots on, the
// upload's refusals (no token, another installation, not a JPEG, too large,
// a second upload, screenshots off), the worker drawing the image again
// without its metadata and rejecting a size it didn't declare, who sees a
// screenshot and the audit of each read, another organization, and the purge.
func TestMonitorScreenshots(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServer(t)
	owner, viewer := newCustomer(t, "owner"), newCustomer(t, "viewer")
	org := newOrgFor(t, orgClient(srv, owner), "Screens").GetId()
	app := newApp(t, srv, owner, org, slugFor("shot")).GetId()
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	mon := monitoringClient(srv, owner)
	if _, err := mon.SetMonitoring(ctx, req(&customerv1.SetMonitoringRequest{OrganizationId: org, AppId: app, Monitoring: "on"})); err != nil {
		t.Fatal(err)
	}
	_, err := monitoringClient(srv, viewer).SetScreenshotCapture(ctx, req(&customerv1.SetScreenshotCaptureRequest{OrganizationId: org, AppId: app, Enabled: true}))
	wantCode(t, "a viewer turning screenshots on", err, connect.CodePermissionDenied)
	set, err := mon.SetScreenshotCapture(ctx, req(&customerv1.SetScreenshotCaptureRequest{OrganizationId: org, AppId: app, Enabled: true}))
	if err != nil || !set.Msg.GetData().GetCaptureScreenshot() {
		t.Fatalf("SetScreenshotCapture = %v, %v", set, err)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'monitoring.screenshots_on' AND outcome = 'success'"); n != 1 {
		t.Fatalf("%d screenshots_on audit events, want 1", n)
	}

	installation := "install-" + uuid.NewString()[:8]
	_, ans, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	tok := ans["token"].(string)
	if ans["capture"].(map[string]any)["screenshot"] != true {
		t.Fatalf("config capture = %v, want screenshots on", ans["capture"])
	}
	_, other, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, "install-other", "4.2.0", ""))
	otherTok := other["token"].(string)

	crash := func(token, typ string, w, h int) string {
		t.Helper()
		id := newV7(t)
		e := map[string]any{"handled": true, "mechanism": "captured",
			"exceptions": []any{map[string]any{"type": typ, "language": "dart", "frames": []any{map[string]any{"function": "Cart.pay", "file": "package:shop/cart.dart", "inApp": true}}}},
			"screenshot": map[string]any{"id": id, "width": w, "height": h, "masks": []any{map[string]any{"x": 2, "y": 4, "w": 20, "h": 6, "kind": "text"}}}}
		if c, ans, _ := postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, token, newV7(t), monitorRecord(t, "error", e))); c != 202 || ans["accepted"] != float64(1) {
			t.Fatalf("records = %d %v", c, ans)
		}
		return id
	}
	unverified := crash("", "UnverifiedError", 40, 80)
	shot := crash(tok, "CartError", 40, 80)
	wrongSize := crash(tok, "SizeError", 40, 80)
	if n := countInOrg(t, org, "SELECT count(*) FROM app_attachments WHERE app_id = $1", app); n != 2 {
		t.Fatalf("%d slots, want 2: none for the error sent without a token", n)
	}

	img := testScreenshotJPEG(t, 40, 80)
	for name, c := range map[string]struct {
		id, token string
		body      []byte
		want      int
	}{
		"no token":             {shot, "", img, 401},
		"forged token":         {shot, "ppmt_forged.abc", img, 401},
		"another installation": {shot, otherTok, img, 404},
		"no slot":              {unverified, tok, img, 404},
		"not a JPEG":           {shot, tok, []byte("<html>hosted</html>"), 400},
		"over 1 MiB":           {shot, tok, append(img, make([]byte, monitor.MaxAttachmentBody)...), 413},
	} {
		if got := uploadScreenshot(t, in, c.id, c.token, c.body); got != c.want {
			t.Errorf("%s: upload = %d, want %d", name, got, c.want)
		}
	}
	if got := uploadScreenshot(t, in, shot, tok, img); got != 202 {
		t.Fatalf("upload = %d, want 202", got)
	}
	if got := uploadScreenshot(t, in, shot, tok, img); got != 404 {
		t.Fatalf("second upload of one slot = %d, want 404", got)
	}
	if got := uploadScreenshot(t, in, wrongSize, tok, testScreenshotJPEG(t, 41, 80)); got != 202 {
		t.Fatalf("upload of the wrong size = %d, want 202 (the worker judges it)", got)
	}
	drain(t)
	storeScreenshots(t)

	events := func(p person, typ string, sensitive bool) *customerv1.IssueEvent {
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
	ev := events(owner, "CartError", true).GetScreenshot()
	if ev.GetId() != shot || ev.GetState() != "ready" || ev.GetWidth() != 40 || len(ev.GetMasks()) != 1 || ev.GetMasks()[0].GetKind() != "text" {
		t.Fatalf("screenshot = %v", ev)
	}
	if s := events(owner, "SizeError", true).GetScreenshot(); s.GetState() != "rejected" {
		t.Fatalf("wrong-size screenshot = %v, want rejected", s)
	}
	if events(viewer, "CartError", false).GetScreenshot() != nil {
		t.Fatal("a read without include_sensitive shows the screenshot")
	}
	if events(owner, "UnverifiedError", true).GetScreenshot() != nil {
		t.Fatal("an unverified error kept its screenshot")
	}

	get := func(p person, id string) ([]byte, error) {
		r, err := monitoringClient(srv, p).GetScreenshot(ctx, req(&customerv1.GetScreenshotRequest{OrganizationId: org, AppId: app, Id: id}))
		if err != nil {
			return nil, err
		}
		return r.Msg.GetData().GetJpeg(), nil
	}
	reads := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'monitoring.sensitive_read' AND outcome = 'success'")
	stored, err := get(owner, shot)
	if err != nil {
		t.Fatal(err)
	}
	if cfg, err := jpeg.DecodeConfig(bytes.NewReader(stored)); err != nil || cfg.Width != 40 || bytes.Contains(stored, []byte("GPS")) {
		t.Fatalf("stored screenshot = %+v, %v; want a 40x80 JPEG without the upload's metadata", cfg, err)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'monitoring.sensitive_read' AND outcome = 'success'"); n != reads+1 {
		t.Fatalf("%d sensitive reads after GetScreenshot, want %d", n, reads+1)
	}
	_, err = get(viewer, shot)
	wantCode(t, "a viewer reading a screenshot", err, connect.CodePermissionDenied)
	_, err = get(owner, wrongSize)
	wantCode(t, "reading a rejected screenshot", err, connect.CodeNotFound)
	stranger := newCustomer(t, "stranger")
	_, err = monitoringClient(srv, stranger).GetScreenshot(ctx, req(&customerv1.GetScreenshotRequest{OrganizationId: org, AppId: app, Id: shot}))
	if connect.CodeOf(err) != connect.CodePermissionDenied && connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("another organization reading a screenshot: %v", err)
	}

	// With screenshots off, an open slot refuses its upload.
	late := crash(tok, "LateError", 40, 80)
	if _, err := mon.SetScreenshotCapture(ctx, req(&customerv1.SetScreenshotCaptureRequest{OrganizationId: org, AppId: app, Enabled: false})); err != nil {
		t.Fatal(err)
	}
	if got := uploadScreenshot(t, in, late, tok, img); got != 409 {
		t.Fatalf("upload with screenshots off = %d, want 409", got)
	}
	crash(tok, "OffError", 40, 80)
	if n := countInOrg(t, org, "SELECT count(*) FROM app_attachments WHERE app_id = $1", app); n != 3 {
		t.Fatalf("%d slots, want 3: none opened while screenshots are off", n)
	}

	_, err = monitoringClient(srv, viewer).PurgeScreenshots(ctx, req(&customerv1.PurgeScreenshotsRequest{OrganizationId: org, AppId: app}))
	wantCode(t, "a viewer purging", err, connect.CodePermissionDenied)
	purged, err := mon.PurgeScreenshots(ctx, req(&customerv1.PurgeScreenshotsRequest{OrganizationId: org, AppId: app}))
	if err != nil || purged.Msg.GetData().GetPurged() != 3 {
		t.Fatalf("PurgeScreenshots = %v, %v; want 3", purged, err)
	}
	storeScreenshots(t)
	if n := countInOrg(t, org, "SELECT count(*) FROM app_attachments WHERE app_id = $1", app); n != 0 {
		t.Fatalf("%d screenshot rows after the purge, want 0", n)
	}
	if _, err := testMonitorStore(t).ReadMonitor(ctx, monitor.AttachmentKey(uuid.MustParse(org), uuid.MustParse(app), uuid.MustParse(shot), monitor.KindScreenshot), 1<<20); err == nil {
		t.Fatal("the purged screenshot is still in the bucket")
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'monitoring.screenshots_purged' AND outcome = 'success'"); n != 1 {
		t.Fatalf("%d purge audit events, want 1", n)
	}
}
