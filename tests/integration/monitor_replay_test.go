//go:build integration

package integration

import (
	"context"
	"encoding/binary"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// TestSessionReplay covers S10 on the server (ADR-0056): the replay rate and
// who sets it, slots only with video on and a rate above 0, segments stored
// like A5's frames and listed by session with its errors, and frames read
// only with monitoring.sensitive.
func TestSessionReplay(t *testing.T) {
	ctx := context.Background()
	srv, in := customerServer(t), ingestServer(t)
	owner, dev, viewer := newCustomer(t, "owner"), newCustomer(t, "dev"), newCustomer(t, "viewer")
	org := newOrgFor(t, orgClient(srv, owner), "Replay").GetId()
	app := newApp(t, srv, owner, org, slugFor("rpl")).GetId()
	join(t, srv, owner, org, dev, customerv1.Role_ROLE_DEVELOPER)
	join(t, srv, owner, org, viewer, customerv1.Role_ROLE_VIEWER)
	mon := monitoringClient(srv, owner)
	if _, err := mon.SetMonitoring(ctx, req(&customerv1.SetMonitoringRequest{OrganizationId: org, AppId: app, Monitoring: "on"})); err != nil {
		t.Fatal(err)
	}
	if _, err := mon.SetVideoCapture(ctx, req(&customerv1.SetVideoCaptureRequest{OrganizationId: org, AppId: app, Enabled: true})); err != nil {
		t.Fatal(err)
	}
	_, err := monitoringClient(srv, dev).SetReplaySampleRate(ctx, req(&customerv1.SetReplaySampleRateRequest{OrganizationId: org, AppId: app, Rate: 1}))
	wantCode(t, "a developer setting the replay rate", err, connect.CodePermissionDenied)
	_, err = mon.SetReplaySampleRate(ctx, req(&customerv1.SetReplaySampleRateRequest{OrganizationId: org, AppId: app, Rate: 1.5}))
	wantCode(t, "a rate over 1", err, connect.CodeInvalidArgument)

	installation := "install-" + uuid.NewString()[:8]
	session := newV7(t)
	replay := func(tok string, segment int, items ...[3]int) string {
		t.Helper()
		id := newV7(t)
		var list []any
		for _, it := range items {
			list = append(list, map[string]any{"t": it[0], "width": it[1], "height": it[2]})
		}
		b := monitorBatch(t, org, app, installation, tok, session,
			monitorRecord(t, "replay", map[string]any{"segment": segment, "frames": map[string]any{"id": id, "items": list}}))
		if c, a, _ := postMonitor(t, in, "/v1/monitor/records", b); c != 202 || a["accepted"] != float64(1) {
			t.Fatalf("records = %d %v", c, a)
		}
		return id
	}
	bundle := func(sizes ...[2]int) []byte {
		var out []byte
		for _, s := range sizes {
			j := testScreenshotJPEG(t, s[0], s[1])
			out = binary.BigEndian.AppendUint32(out, uint32(len(j)))
			out = append(out, j...)
		}
		return out
	}

	// Rate 0: the record is accepted but opens no slot.
	_, ans, _ := postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	tok := ans["token"].(string)
	if caps := ans["capture"].(map[string]any); caps["replays"] != float64(0) {
		t.Fatalf("capture = %v, want replays 0", caps)
	}
	off := replay(tok, 0, [3]int{2000, 20, 40})
	if code := uploadAttachment(t, in, off, tok, "application/vnd.patchpilot.replay", bundle([2]int{20, 40})); code != 409 {
		t.Fatalf("a replay upload with the rate at 0 = %d, want 409", code)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM app_attachments WHERE app_id = $1", app); n != 0 {
		t.Fatalf("%d slots with the rate at 0, want 0", n)
	}

	if _, err := mon.SetReplaySampleRate(ctx, req(&customerv1.SetReplaySampleRateRequest{OrganizationId: org, AppId: app, Rate: 0.25})); err != nil {
		t.Fatal(err)
	}
	_, ans, _ = postMonitor(t, in, "/v1/monitor/config", monitorConfig(org, app, installation, "4.2.0", ""))
	if caps := ans["capture"].(map[string]any); caps["replays"] != float64(0.25) {
		t.Fatalf("capture = %v, want replays 0.25", caps)
	}
	first := replay(tok, 0, [3]int{29000, 20, 40}, [3]int{1000, 20, 40})
	second := replay(tok, 1, [3]int{500, 20, 40})
	if code := uploadAttachment(t, in, first, tok, "application/vnd.patchpilot.replay", bundle([2]int{20, 40}, [2]int{20, 40})); code != 202 {
		t.Fatalf("segment 0 upload = %d", code)
	}
	if code := uploadAttachment(t, in, second, tok, "application/vnd.patchpilot.replay", bundle([2]int{20, 40})); code != 202 {
		t.Fatalf("segment 1 upload = %d", code)
	}
	if code := uploadAttachment(t, in, first, tok, "application/vnd.patchpilot.frames", bundle([2]int{20, 40})); code != 404 {
		t.Fatalf("a replay slot filled as frames = %d, want 404", code)
	}
	postMonitor(t, in, "/v1/monitor/records", monitorBatch(t, org, app, installation, tok, session,
		monitorRecord(t, "error", map[string]any{"handled": true, "mechanism": "captured",
			"exceptions": []any{map[string]any{"type": "ReplayedError", "language": "dart", "frames": []any{}}}})))
	drain(t)
	storeScreenshots(t)

	list, err := monitoringClient(srv, viewer).ListReplays(ctx, req(&customerv1.ListReplaysRequest{OrganizationId: org, AppId: app}))
	if err != nil || len(list.Msg.GetData().GetReplays()) != 1 {
		t.Fatalf("replays = %v, %v", list, err)
	}
	r := list.Msg.GetData().GetReplays()[0]
	if r.GetSessionId() != session || r.GetSegments() != 2 || r.GetErrors() != 1 {
		t.Fatalf("replay = %v", r)
	}
	got, err := monitoringClient(srv, viewer).GetReplay(ctx, req(&customerv1.GetReplayRequest{OrganizationId: org, AppId: app, SessionId: session}))
	if err != nil {
		t.Fatal(err)
	}
	segs := got.Msg.GetData().GetSegments()
	if len(segs) != 2 || segs[0].GetSegment() != 0 || len(segs[0].GetFrameTimes()) != 2 || segs[0].GetFrameTimes()[0] != 29000 ||
		len(got.Msg.GetData().GetErrors()) != 1 || got.Msg.GetData().GetErrors()[0].GetType() != "ReplayedError" {
		t.Fatalf("replay detail = %v", got.Msg.GetData())
	}
	frames, err := mon.GetReplayFrames(ctx, req(&customerv1.GetReplayFramesRequest{OrganizationId: org, AppId: app, Id: segs[0].GetId()}))
	if err != nil || len(frames.Msg.GetData().GetJpegs()) != 2 {
		t.Fatalf("frames = %v, %v", frames, err)
	}
	_, err = monitoringClient(srv, viewer).GetReplayFrames(ctx, req(&customerv1.GetReplayFramesRequest{OrganizationId: org, AppId: app, Id: segs[0].GetId()}))
	wantCode(t, "a viewer reading replay frames", err, connect.CodePermissionDenied)
	number := int32(countInOrg(t, org, "SELECT number FROM app_issues WHERE app_id = $1 AND type = 'ReplayedError'", app))
	evs, err := mon.ListIssueEvents(ctx, req(&customerv1.ListIssueEventsRequest{OrganizationId: org, AppId: app, Number: number}))
	if err != nil || evs.Msg.GetData().GetEvents()[0].GetSessionId() != session {
		t.Fatalf("the event's session = %v, %v", evs, err)
	}
	_, err = mon.GetReplay(ctx, req(&customerv1.GetReplayRequest{OrganizationId: org, AppId: app, SessionId: newV7(t)}))
	wantCode(t, "a session without a replay", err, connect.CodeNotFound)
}
