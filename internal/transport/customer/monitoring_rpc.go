package customer

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
	"github.com/sohantalukder/patchpilot/internal/platform/paging"
)

// monitoringRPC implements customer.v1.Monitoring (ADR-0036, P14 A1).
type monitoringRPC struct {
	orgs *tenancy.Service
	log  *slog.Logger
}

var _ customerv1connect.MonitoringHandler = monitoringRPC{}

func (h monitoringRPC) GetMonitoringSetup(ctx context.Context, r *connect.Request[customerv1.GetMonitoringSetupRequest]) (*connect.Response[customerv1.GetMonitoringSetupResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetMonitoringSetupRequest) (*customerv1.GetMonitoringSetupResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		s, err := h.orgs.GetMonitoringSetup(ctx, tenancy.IdentityActor(me), orgID, appID)
		if err != nil {
			return nil, err
		}
		return &customerv1.GetMonitoringSetupResponse{Data: monitoringSetupToProto(s)}, nil
	})
}

func (h monitoringRPC) SetMonitoring(ctx context.Context, r *connect.Request[customerv1.SetMonitoringRequest]) (*connect.Response[customerv1.SetMonitoringResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.SetMonitoringRequest) (*customerv1.SetMonitoringResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		actor := tenancy.IdentityActor(me)
		if err := h.orgs.SetMonitoring(ctx, actor, orgID, appID, m.GetMonitoring()); err != nil {
			return nil, err
		}
		s, err := h.orgs.GetMonitoringSetup(ctx, actor, orgID, appID)
		if err != nil {
			return nil, err
		}
		return &customerv1.SetMonitoringResponse{Data: monitoringSetupToProto(s)}, nil
	})
}

func monitoringSetupToProto(s tenancy.MonitoringSetup) *customerv1.MonitoringSetup {
	out := &customerv1.MonitoringSetup{Monitoring: s.Monitoring, UpdateTime: optTimestamp(s.UpdatedAt),
		SdkSeenTime: optTimestamp(s.SDKSeenAt), TestErrorTime: optTimestamp(s.TestErrorAt),
		NewestBundleSha256: s.NewestBundle, NewestBundleAppVersion: s.NewestBundleVersion, NewestBundleMap: s.NewestBundleMap,
		CaptureScreenshot: s.CaptureScreenshot, CaptureVideo: s.CaptureVideo}
	if !s.FirstRecordDay.IsZero() {
		out.FirstRecordDay = day(s.FirstRecordDay)
	}
	return out
}

func (h monitoringRPC) ListIssues(ctx context.Context, r *connect.Request[customerv1.ListIssuesRequest]) (*connect.Response[customerv1.ListIssuesResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListIssuesRequest) (*customerv1.ListIssuesResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		f := m.GetFilter()
		p, err := h.orgs.ListIssues(ctx, tenancy.IdentityActor(me), orgID, appID, int(m.GetDays()),
			tenancy.IssueFilter{State: f.GetState(), Platform: f.GetPlatform(), AppVersion: f.GetAppVersion(), VerifiedOnly: f.GetVerifiedOnly()},
			paging.Request{Size: m.GetPageSize(), Token: m.GetPageToken()})
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListIssuesData{NextPageToken: p.Next}
		for _, i := range p.Issues {
			out.Issues = append(out.Issues, issueToProto(i))
		}
		return &customerv1.ListIssuesResponse{Data: out}, nil
	})
}

func (h monitoringRPC) GetIssue(ctx context.Context, r *connect.Request[customerv1.GetIssueRequest]) (*connect.Response[customerv1.GetIssueResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetIssueRequest) (*customerv1.GetIssueResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		i, versions, err := h.orgs.GetIssue(ctx, tenancy.IdentityActor(me), orgID, appID, int(m.GetNumber()), int(m.GetDays()), m.GetVerifiedOnly())
		if err != nil {
			return nil, err
		}
		out := &customerv1.GetIssueData{Issue: issueToProto(i)}
		for _, v := range versions {
			out.Versions = append(out.Versions, &customerv1.VersionCount{AppVersion: v.AppVersion, Events: v.Events})
		}
		return &customerv1.GetIssueResponse{Data: out}, nil
	})
}

func (h monitoringRPC) ListIssueEvents(ctx context.Context, r *connect.Request[customerv1.ListIssueEventsRequest]) (*connect.Response[customerv1.ListIssueEventsResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListIssueEventsRequest) (*customerv1.ListIssueEventsResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		events, next, err := h.orgs.ListIssueEvents(ctx, tenancy.IdentityActor(me), orgID, appID, int(m.GetNumber()),
			paging.Request{Size: m.GetPageSize(), Token: m.GetPageToken()}, m.GetIncludeSensitive())
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListIssueEventsData{NextPageToken: next}
		for _, e := range events {
			out.Events = append(out.Events, issueEventToProto(e))
		}
		return &customerv1.ListIssueEventsResponse{Data: out}, nil
	})
}

func (h monitoringRPC) SetIssueState(ctx context.Context, r *connect.Request[customerv1.SetIssueStateRequest]) (*connect.Response[customerv1.SetIssueStateResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.SetIssueStateRequest) (*customerv1.SetIssueStateResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		n, err := h.orgs.SetIssueState(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetNumbers(), m.GetState())
		if err != nil {
			return nil, err
		}
		return &customerv1.SetIssueStateResponse{Data: &customerv1.SetIssueStateData{Changed: int32(n)}}, nil
	})
}

func (h monitoringRPC) FindInstallations(ctx context.Context, r *connect.Request[customerv1.FindInstallationsRequest]) (*connect.Response[customerv1.FindInstallationsResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.FindInstallationsRequest) (*customerv1.FindInstallationsResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		found, err := h.orgs.FindInstallations(ctx, tenancy.IdentityActor(me), orgID, appID, strings.ToLower(strings.TrimSpace(m.GetQuery())))
		if err != nil {
			return nil, err
		}
		out := &customerv1.FindInstallationsData{}
		for _, i := range found {
			out.Installations = append(out.Installations, &customerv1.MonitoredInstallation{Id: i.ID, Platform: i.Platform, AppVersion: i.AppVersion,
				LastSeenTime: optTimestamp(i.LastSeen)})
		}
		return &customerv1.FindInstallationsResponse{Data: out}, nil
	})
}

func (h monitoringRPC) GetInstallationRecords(ctx context.Context, r *connect.Request[customerv1.GetInstallationRecordsRequest]) (*connect.Response[customerv1.GetInstallationRecordsResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetInstallationRecordsRequest) (*customerv1.GetInstallationRecordsResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		entries, err := h.orgs.InstallationRecords(ctx, tenancy.IdentityActor(me), orgID, appID, strings.ToLower(m.GetInstallation()))
		if err != nil {
			return nil, err
		}
		out := &customerv1.GetInstallationRecordsData{}
		for _, e := range entries {
			out.Entries = append(out.Entries, &customerv1.TimelineEntry{Time: optTimestamp(e.Time), Kind: e.Kind, SessionId: e.SessionID.String(),
				Title: e.Title, Text: e.Text, IssueNumber: int32(e.IssueNumber), AppVersion: e.AppVersion})
		}
		return &customerv1.GetInstallationRecordsResponse{Data: out}, nil
	})
}

func (h monitoringRPC) DeleteInstallationRecords(ctx context.Context, r *connect.Request[customerv1.DeleteInstallationRecordsRequest]) (*connect.Response[customerv1.DeleteInstallationRecordsResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.DeleteInstallationRecordsRequest) (*customerv1.DeleteInstallationRecordsResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		if err := h.orgs.DeleteInstallationRecords(ctx, tenancy.IdentityActor(me), orgID, appID, strings.ToLower(m.GetInstallation())); err != nil {
			return nil, err
		}
		return &customerv1.DeleteInstallationRecordsResponse{Data: &customerv1.DeleteInstallationRecordsData{Installation: strings.ToLower(m.GetInstallation())}}, nil
	})
}

func issueToProto(i tenancy.Issue) *customerv1.Issue {
	return &customerv1.Issue{Number: int32(i.Number), Type: i.Type, Message: i.Message, Culprit: i.Culprit, Language: i.Language, Mechanism: i.Mechanism,
		Handled: i.Handled, Platforms: i.Platforms, State: i.State, Unsymbolicated: i.Unsymbolicated, Overflow: i.Overflow,
		FirstSeenTime: optTimestamp(i.FirstSeen), LastSeenTime: optTimestamp(i.LastSeen), FirstAppVersion: i.FirstAppVersion, LastAppVersion: i.LastAppVersion,
		RegressedTime: optTimestamp(i.RegressedAt), ResolvedTime: optTimestamp(i.ResolvedAt), Events: i.Events, Installations: i.Installations,
		Daily: i.Daily, TotalEvents: i.TotalEvents}
}

func issueEventToProto(e tenancy.IssueEvent) *customerv1.IssueEvent {
	x := e.Error
	out := &customerv1.IssueEvent{Id: e.ID.String(), Time: optTimestamp(e.Time), Platform: e.Platform, Installation: e.Installation, Verified: e.Verified,
		Handled: x.Handled != nil && *x.Handled, Mechanism: x.Mechanism, AppVersion: e.AppVersion, AppBuild: e.AppBuild, UpdateId: e.UpdateID,
		Channel: e.Channel, Sdk: e.SDK, RawTrace: x.RawTrace, Device: map[string]string{}, State: map[string]string{}, Tags: x.Tags,
		Flags: map[string]string{}, LaunchCrash: x.LaunchCrash, UserIdHash: e.UserHash}
	for _, ex := range x.Exceptions {
		pe := &customerv1.ErrorException{Type: ex.Type, Message: ex.Message, Language: ex.Language}
		for _, f := range ex.Frames {
			sf := &customerv1.StackFrame{Function: f.Function, File: f.File, Module: f.Module, Line: f.Line, Column: f.Column, InApp: f.InApp, Address: f.Address}
			if c := f.Context; c != nil {
				sf.Context = &customerv1.SourceContext{Pre: c.Pre, Line: c.Line, Post: c.Post}
			}
			pe.Frames = append(pe.Frames, sf)
		}
		out.Exceptions = append(out.Exceptions, pe)
	}
	for _, raw := range x.Steps {
		if s := stepToProto(raw); s != nil {
			out.Steps = append(out.Steps, s)
		}
	}
	for k, v := range e.Device {
		out.Device[k] = fmt.Sprint(v)
	}
	for k, v := range x.State {
		out.State[k] = strings.Trim(string(v), `"`)
	}
	for k, v := range x.Flags {
		out.Flags[k] = string(v)
	}
	if x.DataRevision != nil {
		out.DataRevision = x.DataRevision.String()
	}
	if s := x.Symbolication; s != nil {
		out.Symbolication, out.BundleSha256 = s.Status, s.BundleSHA256
	}
	if sh := x.Screenshot; sh != nil {
		out.Screenshot = &customerv1.Screenshot{Id: sh.ID.String(), Width: int32(sh.Width), Height: int32(sh.Height), State: e.ScreenshotState}
		for _, m := range sh.Masks {
			out.Screenshot.Masks = append(out.Screenshot.Masks, &customerv1.ScreenshotMask{X: int32(m.X), Y: int32(m.Y), W: int32(m.W), H: int32(m.H), Kind: m.Kind})
		}
	}
	if f := x.Frames; f != nil {
		out.Frames = &customerv1.Frames{Id: f.ID.String(), State: e.FramesState}
		for _, it := range f.Items {
			out.Frames.Items = append(out.Frames.Items, &customerv1.FrameInfo{MsBefore: int32(it.T), Width: int32(it.Width), Height: int32(it.Height)})
		}
	}
	return out
}

func (h monitoringRPC) SetVideoCapture(ctx context.Context, r *connect.Request[customerv1.SetVideoCaptureRequest]) (*connect.Response[customerv1.SetVideoCaptureResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.SetVideoCaptureRequest) (*customerv1.SetVideoCaptureResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		actor := tenancy.IdentityActor(me)
		if err := h.orgs.SetVideoCapture(ctx, actor, orgID, appID, m.GetEnabled()); err != nil {
			return nil, err
		}
		s, err := h.orgs.GetMonitoringSetup(ctx, actor, orgID, appID)
		if err != nil {
			return nil, err
		}
		return &customerv1.SetVideoCaptureResponse{Data: monitoringSetupToProto(s)}, nil
	})
}

func (h monitoringRPC) GetFrames(ctx context.Context, r *connect.Request[customerv1.GetFramesRequest]) (*connect.Response[customerv1.GetFramesResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetFramesRequest) (*customerv1.GetFramesResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		id, err := uuid.Parse(m.GetId())
		if err != nil {
			return nil, fmt.Errorf("%w: id must be a UUID", tenancy.ErrInvalidArgument)
		}
		frames, err := h.orgs.GetFrames(ctx, tenancy.IdentityActor(me), orgID, appID, id)
		if err != nil {
			return nil, err
		}
		return &customerv1.GetFramesResponse{Data: &customerv1.GetFramesData{Jpegs: frames}}, nil
	})
}

func (h monitoringRPC) SetScreenshotCapture(ctx context.Context, r *connect.Request[customerv1.SetScreenshotCaptureRequest]) (*connect.Response[customerv1.SetScreenshotCaptureResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.SetScreenshotCaptureRequest) (*customerv1.SetScreenshotCaptureResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		actor := tenancy.IdentityActor(me)
		if err := h.orgs.SetScreenshotCapture(ctx, actor, orgID, appID, m.GetEnabled()); err != nil {
			return nil, err
		}
		s, err := h.orgs.GetMonitoringSetup(ctx, actor, orgID, appID)
		if err != nil {
			return nil, err
		}
		return &customerv1.SetScreenshotCaptureResponse{Data: monitoringSetupToProto(s)}, nil
	})
}

func (h monitoringRPC) GetScreenshot(ctx context.Context, r *connect.Request[customerv1.GetScreenshotRequest]) (*connect.Response[customerv1.GetScreenshotResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetScreenshotRequest) (*customerv1.GetScreenshotResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		id, err := uuid.Parse(m.GetId())
		if err != nil {
			return nil, fmt.Errorf("%w: id must be a UUID", tenancy.ErrInvalidArgument)
		}
		img, err := h.orgs.GetScreenshot(ctx, tenancy.IdentityActor(me), orgID, appID, id)
		if err != nil {
			return nil, err
		}
		return &customerv1.GetScreenshotResponse{Data: &customerv1.GetScreenshotData{Jpeg: img}}, nil
	})
}

func (h monitoringRPC) PurgeScreenshots(ctx context.Context, r *connect.Request[customerv1.PurgeScreenshotsRequest]) (*connect.Response[customerv1.PurgeScreenshotsResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.PurgeScreenshotsRequest) (*customerv1.PurgeScreenshotsResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		n, err := h.orgs.PurgeScreenshots(ctx, tenancy.IdentityActor(me), orgID, appID)
		if err != nil {
			return nil, err
		}
		return &customerv1.PurgeScreenshotsResponse{Data: &customerv1.PurgeScreenshotsData{Purged: n}}, nil
	})
}

// stepToProto describes one stored step in a few words; a step that isn't readable is left out.
func stepToProto(raw []byte) *customerv1.ErrorStep {
	var s struct {
		Time       int64  `json:"time"`
		Type       string `json:"type"`
		Name       string `json:"name"`
		Event      string `json:"event"`
		State      string `json:"state"`
		Method     string `json:"method"`
		Host       string `json:"host"`
		Path       string `json:"path"`
		Status     int    `json:"status"`
		DurationMs int64  `json:"durationMs"`
		Severity   string `json:"severity"`
		Body       string `json:"body"`
		Target     string `json:"target"`
	}
	if json.Unmarshal(raw, &s) != nil {
		return nil
	}
	text := map[string]string{
		"screen": s.Name, "lifecycle": s.Event, "network": s.State, "log": strings.TrimSpace(s.Severity + ": " + s.Body),
		"step": s.Body, "tap": s.Target,
		"http": fmt.Sprintf("%s %s%s → %d in %d ms", s.Method, s.Host, s.Path, s.Status, s.DurationMs),
	}[s.Type]
	return &customerv1.ErrorStep{Time: optTimestamp(time.UnixMilli(s.Time)), Type: s.Type, Text: text}
}

func (h monitoringRPC) ListSymbolFiles(ctx context.Context, r *connect.Request[customerv1.ListSymbolFilesRequest]) (*connect.Response[customerv1.ListSymbolFilesResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListSymbolFilesRequest) (*customerv1.ListSymbolFilesResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		files, err := h.orgs.ListSymbolFiles(ctx, tenancy.IdentityActor(me), orgID, appID)
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListSymbolFilesData{}
		for _, f := range files {
			out.Files = append(out.Files, &customerv1.SymbolFileInfo{BundleSha256: f.BundleSHA256, Platform: f.Platform, AppVersion: f.AppVersion, Status: f.Status,
				RejectReason: f.RejectReason, SizeBytes: f.SizeBytes, CreateTime: optTimestamp(f.CreatedAt), ReadyTime: optTimestamp(f.ReadyAt)})
		}
		return &customerv1.ListSymbolFilesResponse{Data: out}, nil
	})
}
