package customer

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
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
		CaptureScreenshot: s.CaptureScreenshot, CaptureVideo: s.CaptureVideo, TraceSampleRate: s.TraceSampleRate, ReplaySampleRate: s.ReplaySampleRate, ProfileSampleRate: s.ProfileSampleRate}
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
		f := issueFilter(m.GetFilter())
		f.Assignee = assigneeFilter(f.Assignee, me)
		p, err := h.orgs.ListIssues(ctx, tenancy.IdentityActor(me), orgID, appID, int(m.GetDays()), f,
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
			out.Versions = append(out.Versions, &customerv1.VersionCount{AppVersion: v.AppVersion, Events: v.Events, FirstSeenTime: optTimestamp(v.FirstSeen)})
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
		events, next, err := h.orgs.ListIssueEvents(ctx, tenancy.IdentityActor(me), orgID, appID, int(m.GetNumber()), m.GetOrder(),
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
		n, err := h.orgs.SetIssueState(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetNumbers(), m.GetState(),
			tenancy.StateOptions{NextRelease: m.GetNextRelease(), IgnoreHours: int(m.GetIgnoreHours()), IgnoreEvents: int(m.GetIgnoreEvents()),
				IgnoreUntilEscalating: m.GetIgnoreUntilEscalating()})
		if err != nil {
			return nil, err
		}
		return &customerv1.SetIssueStateResponse{Data: &customerv1.SetIssueStateData{Changed: int32(n)}}, nil
	})
}

func (h monitoringRPC) MarkIssuesReviewed(ctx context.Context, r *connect.Request[customerv1.MarkIssuesReviewedRequest]) (*connect.Response[customerv1.MarkIssuesReviewedResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.MarkIssuesReviewedRequest) (*customerv1.MarkIssuesReviewedResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		n, err := h.orgs.MarkIssuesReviewed(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetNumbers())
		if err != nil {
			return nil, err
		}
		return &customerv1.MarkIssuesReviewedResponse{Data: &customerv1.MarkIssuesReviewedData{Marked: int32(n)}}, nil
	})
}

func (h monitoringRPC) SuggestIssueSearch(ctx context.Context, r *connect.Request[customerv1.SuggestIssueSearchRequest]) (*connect.Response[customerv1.SuggestIssueSearchResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.SuggestIssueSearchRequest) (*customerv1.SuggestIssueSearchResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		values, err := h.orgs.SuggestIssueSearch(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetKey(), m.GetText(), int(m.GetDays()))
		if err != nil {
			return nil, err
		}
		out := &customerv1.SuggestIssueSearchData{}
		for _, v := range values {
			out.Values = append(out.Values, &customerv1.SearchValue{Value: v.Value, Events: v.Events})
		}
		return &customerv1.SuggestIssueSearchResponse{Data: out}, nil
	})
}

func logToProto(l tenancy.LogRecord) *customerv1.LogRecord {
	out := &customerv1.LogRecord{Id: l.ID.String(), Time: optTimestamp(l.Time), Severity: l.Severity, Logger: l.Logger, Body: l.Body, Truncated: l.Truncated,
		Attributes: map[string]string{}, SessionId: l.SessionID.String(), Installation: l.Installation, Platform: l.Platform, AppVersion: l.AppVersion,
		AppBuild: l.AppBuild, Channel: l.Channel, Screen: l.Screen, Device: map[string]string{}, Sdk: l.SDK, Verified: l.Verified, Debug: l.Debug,
		TraceId: l.TraceID, SpanId: l.SpanID}
	for k, v := range l.Attributes {
		out.Attributes[k] = jsonText(v)
	}
	for k, v := range l.Device {
		out.Device[k] = jsonText(v)
	}
	return out
}

func (h monitoringRPC) GetTrace(ctx context.Context, r *connect.Request[customerv1.GetTraceRequest]) (*connect.Response[customerv1.GetTraceResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetTraceRequest) (*customerv1.GetTraceResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		t, err := h.orgs.GetTrace(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetTraceId())
		if err != nil {
			return nil, err
		}
		out := &customerv1.GetTraceData{Truncated: t.Truncated}
		for _, sp := range t.Spans {
			p := &customerv1.TraceSpan{Id: sp.ID.String(), Time: optTimestamp(sp.Time), SpanId: sp.SpanID, ParentSpanId: sp.ParentSpanID, Op: sp.Op,
				Description: sp.Description, DurationMs: sp.DurationMs, Status: sp.Status, Data: map[string]string{}, Screen: sp.Screen, Platform: sp.Platform,
				Channel: sp.Channel, AppVersion: sp.AppVersion, AppBuild: sp.AppBuild, Installation: sp.Installation, Device: map[string]string{}}
			for k, v := range sp.Data {
				p.Data[k] = jsonText(v)
			}
			for k, v := range sp.Device {
				p.Device[k] = jsonText(v)
			}
			out.Spans = append(out.Spans, p)
		}
		for _, e := range t.Errors {
			out.Errors = append(out.Errors, &customerv1.TraceError{Id: e.ID.String(), Time: optTimestamp(e.Time), SpanId: e.SpanID, IssueNumber: int32(e.IssueNumber),
				Type: e.Type, Message: e.Message})
		}
		for _, l := range t.Logs {
			out.Logs = append(out.Logs, logToProto(l))
		}
		return &customerv1.GetTraceResponse{Data: out}, nil
	})
}

func (h monitoringRPC) SetTraceSampleRate(ctx context.Context, r *connect.Request[customerv1.SetTraceSampleRateRequest]) (*connect.Response[customerv1.SetTraceSampleRateResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.SetTraceSampleRateRequest) (*customerv1.SetTraceSampleRateResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		if err := h.orgs.SetTraceSampleRate(ctx, tenancy.IdentityActor(me), orgID, appID, float64(m.GetRate())); err != nil {
			return nil, err
		}
		return &customerv1.SetTraceSampleRateResponse{Data: &customerv1.SetTraceSampleRateData{Rate: m.GetRate()}}, nil
	})
}

func exploreSpec(s *customerv1.ExploreSpec) tenancy.ExploreSpec {
	return tenancy.ExploreSpec{Dataset: s.GetDataset(), Measure: s.GetMeasure(), GroupBy: s.GetGroupBy(), Query: s.GetQuery(), Days: int(s.GetDays())}
}

func savedExploreToProto(x tenancy.SavedExplore) *customerv1.SavedExploreQuery {
	s := x.Spec
	return &customerv1.SavedExploreQuery{Id: x.ID.String(), Name: x.Name, CreateTime: optTimestamp(x.CreatedAt),
		Spec: &customerv1.ExploreSpec{Dataset: s.Dataset, Measure: s.Measure, GroupBy: s.GroupBy, Query: s.Query, Days: int32(s.Days)}}
}

func (h monitoringRPC) RunExplore(ctx context.Context, r *connect.Request[customerv1.RunExploreRequest]) (*connect.Response[customerv1.RunExploreResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.RunExploreRequest) (*customerv1.RunExploreResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		res, err := h.orgs.RunExplore(ctx, tenancy.IdentityActor(me), orgID, appID, exploreSpec(m.GetSpec()))
		if err != nil {
			return nil, err
		}
		out := &customerv1.RunExploreData{Interval: res.Interval}
		for _, g := range res.Groups {
			out.Groups = append(out.Groups, &customerv1.ExploreGroup{Group: g.Group, Value: g.Value, Rows: g.Rows})
		}
		for _, p := range res.Points {
			out.Points = append(out.Points, &customerv1.ExplorePoint{Group: p.Group, Time: optTimestamp(p.Time), Value: p.Value})
		}
		return &customerv1.RunExploreResponse{Data: out}, nil
	})
}

func (h monitoringRPC) ListExploreQueries(ctx context.Context, r *connect.Request[customerv1.ListExploreQueriesRequest]) (*connect.Response[customerv1.ListExploreQueriesResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListExploreQueriesRequest) (*customerv1.ListExploreQueriesResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		list, err := h.orgs.ListExploreQueries(ctx, tenancy.IdentityActor(me), orgID, appID)
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListExploreQueriesData{}
		for _, x := range list {
			out.Queries = append(out.Queries, savedExploreToProto(x))
		}
		return &customerv1.ListExploreQueriesResponse{Data: out}, nil
	})
}

func (h monitoringRPC) SaveExploreQuery(ctx context.Context, r *connect.Request[customerv1.SaveExploreQueryRequest]) (*connect.Response[customerv1.SaveExploreQueryResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.SaveExploreQueryRequest) (*customerv1.SaveExploreQueryResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		x, err := h.orgs.SaveExploreQuery(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetName(), exploreSpec(m.GetSpec()))
		if err != nil {
			return nil, err
		}
		return &customerv1.SaveExploreQueryResponse{Data: &customerv1.SaveExploreQueryData{Query: savedExploreToProto(x)}}, nil
	})
}

func (h monitoringRPC) DeleteExploreQuery(ctx context.Context, r *connect.Request[customerv1.DeleteExploreQueryRequest]) (*connect.Response[customerv1.DeleteExploreQueryResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.DeleteExploreQueryRequest) (*customerv1.DeleteExploreQueryResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		id, err := parseID(m.GetId())
		if err != nil {
			return nil, err
		}
		if err := h.orgs.DeleteExploreQuery(ctx, tenancy.IdentityActor(me), orgID, appID, id); err != nil {
			return nil, err
		}
		return &customerv1.DeleteExploreQueryResponse{Data: &customerv1.DeleteExploreQueryData{Deleted: true}}, nil
	})
}

func widgetsFromProto(in []*customerv1.DashboardWidget) []tenancy.Widget {
	out := make([]tenancy.Widget, 0, len(in))
	for _, w := range in {
		out = append(out, tenancy.Widget{ID: w.GetId(), Title: w.GetTitle(), Kind: w.GetKind(), Width: int(w.GetWidth()), Dataset: w.GetDataset(),
			Measure: w.GetMeasure(), GroupBy: w.GetGroupBy(), Query: w.GetQuery()})
	}
	return out
}

func dashboardToProto(d tenancy.Dashboard) *customerv1.Dashboard {
	out := &customerv1.Dashboard{Id: d.ID.String(), Name: d.Name, Days: int32(d.Days), WidgetCount: int32(d.WidgetCount), Version: int32(d.Version),
		UpdateTime: optTimestamp(d.UpdatedAt), UpdatedBy: d.UpdatedBy}
	for _, w := range d.Widgets {
		out.Widgets = append(out.Widgets, &customerv1.DashboardWidget{Id: w.ID, Title: w.Title, Kind: w.Kind, Width: int32(w.Width), Dataset: w.Dataset,
			Measure: w.Measure, GroupBy: w.GroupBy, Query: w.Query})
	}
	return out
}

func (h monitoringRPC) ListDashboards(ctx context.Context, r *connect.Request[customerv1.ListDashboardsRequest]) (*connect.Response[customerv1.ListDashboardsResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListDashboardsRequest) (*customerv1.ListDashboardsResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		list, err := h.orgs.ListDashboards(ctx, tenancy.IdentityActor(me), orgID, appID)
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListDashboardsData{}
		for _, d := range list {
			out.Dashboards = append(out.Dashboards, dashboardToProto(d))
		}
		return &customerv1.ListDashboardsResponse{Data: out}, nil
	})
}

func (h monitoringRPC) GetDashboard(ctx context.Context, r *connect.Request[customerv1.GetDashboardRequest]) (*connect.Response[customerv1.GetDashboardResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetDashboardRequest) (*customerv1.GetDashboardResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		id, err := parseID(m.GetId())
		if err != nil {
			return nil, err
		}
		d, err := h.orgs.GetDashboard(ctx, tenancy.IdentityActor(me), orgID, appID, id)
		if err != nil {
			return nil, err
		}
		return &customerv1.GetDashboardResponse{Data: &customerv1.GetDashboardData{Dashboard: dashboardToProto(d)}}, nil
	})
}

func (h monitoringRPC) CreateDashboard(ctx context.Context, r *connect.Request[customerv1.CreateDashboardRequest]) (*connect.Response[customerv1.CreateDashboardResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.CreateDashboardRequest) (*customerv1.CreateDashboardResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		d, err := h.orgs.CreateDashboard(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetTemplate(), m.GetName(), int(m.GetDays()), widgetsFromProto(m.GetWidgets()))
		if err != nil {
			return nil, err
		}
		return &customerv1.CreateDashboardResponse{Data: &customerv1.CreateDashboardData{Dashboard: dashboardToProto(d)}}, nil
	})
}

func (h monitoringRPC) UpdateDashboard(ctx context.Context, r *connect.Request[customerv1.UpdateDashboardRequest]) (*connect.Response[customerv1.UpdateDashboardResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.UpdateDashboardRequest) (*customerv1.UpdateDashboardResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		id, err := parseID(m.GetId())
		if err != nil {
			return nil, err
		}
		d, err := h.orgs.UpdateDashboard(ctx, tenancy.IdentityActor(me), orgID, appID, id, int(m.GetVersion()), m.GetName(), int(m.GetDays()), widgetsFromProto(m.GetWidgets()))
		if err != nil {
			return nil, err
		}
		return &customerv1.UpdateDashboardResponse{Data: &customerv1.UpdateDashboardData{Dashboard: dashboardToProto(d)}}, nil
	})
}

func (h monitoringRPC) DeleteDashboard(ctx context.Context, r *connect.Request[customerv1.DeleteDashboardRequest]) (*connect.Response[customerv1.DeleteDashboardResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.DeleteDashboardRequest) (*customerv1.DeleteDashboardResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		id, err := parseID(m.GetId())
		if err != nil {
			return nil, err
		}
		if err := h.orgs.DeleteDashboard(ctx, tenancy.IdentityActor(me), orgID, appID, id); err != nil {
			return nil, err
		}
		return &customerv1.DeleteDashboardResponse{Data: &customerv1.DeleteDashboardData{Deleted: true}}, nil
	})
}

func (h monitoringRPC) ListLogs(ctx context.Context, r *connect.Request[customerv1.ListLogsRequest]) (*connect.Response[customerv1.ListLogsResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListLogsRequest) (*customerv1.ListLogsResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		logs, next, err := h.orgs.ListLogs(ctx, tenancy.IdentityActor(me), orgID, appID, int(m.GetDays()), m.GetQuery(),
			paging.Request{Size: m.GetPageSize(), Token: m.GetPageToken()})
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListLogsData{NextPageToken: next}
		for _, l := range logs {
			out.Logs = append(out.Logs, logToProto(l))
		}
		return &customerv1.ListLogsResponse{Data: out}, nil
	})
}

func (h monitoringRPC) ListEventLogs(ctx context.Context, r *connect.Request[customerv1.ListEventLogsRequest]) (*connect.Response[customerv1.ListEventLogsResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListEventLogsRequest) (*customerv1.ListEventLogsResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		eventID, err := parseID(m.GetEventId())
		if err != nil {
			return nil, err
		}
		logs, err := h.orgs.EventLogs(ctx, tenancy.IdentityActor(me), orgID, appID, int(m.GetNumber()), eventID)
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListEventLogsData{}
		for _, l := range logs {
			out.Logs = append(out.Logs, logToProto(l))
		}
		return &customerv1.ListEventLogsResponse{Data: out}, nil
	})
}

func (h monitoringRPC) SetIssuePriority(ctx context.Context, r *connect.Request[customerv1.SetIssuePriorityRequest]) (*connect.Response[customerv1.SetIssuePriorityResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.SetIssuePriorityRequest) (*customerv1.SetIssuePriorityResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		if err := h.orgs.SetIssuePriority(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetNumber(), m.GetPriority()); err != nil {
			return nil, err
		}
		return &customerv1.SetIssuePriorityResponse{Data: &customerv1.SetIssuePriorityData{Priority: m.GetPriority()}}, nil
	})
}

// assigneeFilter turns the filter's "me" into the caller's identity ID.
func assigneeFilter(v string, me uuid.UUID) string {
	if v == "me" {
		return me.String()
	}
	return v
}

func activityToProto(a tenancy.IssueActivity) *customerv1.IssueActivityEntry {
	return &customerv1.IssueActivityEntry{Id: a.ID.String(), Kind: a.Kind, ActorId: idOrEmpty(a.ActorID), ActorName: a.ActorName, Value: a.Value,
		ValueName: a.ValueName, Body: a.Body, CreateTime: optTimestamp(a.CreatedAt)}
}

func (h monitoringRPC) SetIssueAssignee(ctx context.Context, r *connect.Request[customerv1.SetIssueAssigneeRequest]) (*connect.Response[customerv1.SetIssueAssigneeResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.SetIssueAssigneeRequest) (*customerv1.SetIssueAssigneeResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		assignee := uuid.Nil
		if m.GetAssigneeId() != "" {
			if assignee, err = parseID(m.GetAssigneeId()); err != nil {
				return nil, err
			}
		}
		numbers := m.GetNumbers()
		if m.GetNumber() != 0 {
			numbers = append(numbers, m.GetNumber())
		}
		n, err := h.orgs.SetIssueAssignee(ctx, tenancy.IdentityActor(me), orgID, appID, numbers, assignee)
		if err != nil {
			return nil, err
		}
		return &customerv1.SetIssueAssigneeResponse{Data: &customerv1.SetIssueAssigneeData{AssigneeId: m.GetAssigneeId(), Changed: int32(n)}}, nil
	})
}

func (h monitoringRPC) ListIssueActivity(ctx context.Context, r *connect.Request[customerv1.ListIssueActivityRequest]) (*connect.Response[customerv1.ListIssueActivityResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListIssueActivityRequest) (*customerv1.ListIssueActivityResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		list, err := h.orgs.ListIssueActivity(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetNumber())
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListIssueActivityData{}
		for _, a := range list {
			out.Entries = append(out.Entries, activityToProto(a))
		}
		return &customerv1.ListIssueActivityResponse{Data: out}, nil
	})
}

func (h monitoringRPC) AddIssueComment(ctx context.Context, r *connect.Request[customerv1.AddIssueCommentRequest]) (*connect.Response[customerv1.AddIssueCommentResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.AddIssueCommentRequest) (*customerv1.AddIssueCommentResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		a, err := h.orgs.AddIssueComment(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetNumber(), m.GetBody())
		if err != nil {
			return nil, err
		}
		return &customerv1.AddIssueCommentResponse{Data: &customerv1.AddIssueCommentData{Entry: activityToProto(a)}}, nil
	})
}

func (h monitoringRPC) DeleteIssueComment(ctx context.Context, r *connect.Request[customerv1.DeleteIssueCommentRequest]) (*connect.Response[customerv1.DeleteIssueCommentResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.DeleteIssueCommentRequest) (*customerv1.DeleteIssueCommentResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		id, err := parseID(m.GetId())
		if err != nil {
			return nil, err
		}
		if err := h.orgs.DeleteIssueComment(ctx, tenancy.IdentityActor(me), orgID, appID, id); err != nil {
			return nil, err
		}
		return &customerv1.DeleteIssueCommentResponse{Data: &customerv1.DeleteIssueCommentData{Deleted: true}}, nil
	})
}

func (h monitoringRPC) ListIssueTags(ctx context.Context, r *connect.Request[customerv1.ListIssueTagsRequest]) (*connect.Response[customerv1.ListIssueTagsResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListIssueTagsRequest) (*customerv1.ListIssueTagsResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		tags, err := h.orgs.ListIssueTags(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetNumber(), int(m.GetDays()))
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListIssueTagsData{}
		for _, t := range tags {
			out.Values = append(out.Values, &customerv1.IssueTagValue{Key: t.Key, Value: t.Value, Events: t.Events, Total: t.Total})
		}
		return &customerv1.ListIssueTagsResponse{Data: out}, nil
	})
}

func (h monitoringRPC) GetBuildPackages(ctx context.Context, r *connect.Request[customerv1.GetBuildPackagesRequest]) (*connect.Response[customerv1.GetBuildPackagesResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetBuildPackagesRequest) (*customerv1.GetBuildPackagesResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		b, err := h.orgs.GetBuildPackages(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetPlatform(), m.GetAppVersion(), m.GetAppBuild())
		if err != nil {
			return nil, err
		}
		out := &customerv1.GetBuildPackagesData{UpdateTime: optTimestamp(b.UpdatedAt)}
		for _, p := range b.Packages {
			out.Packages = append(out.Packages, &customerv1.BuildPackage{Name: p.Name, Version: p.Version})
		}
		return &customerv1.GetBuildPackagesResponse{Data: out}, nil
	})
}

func (h monitoringRPC) MergeIssues(ctx context.Context, r *connect.Request[customerv1.MergeIssuesRequest]) (*connect.Response[customerv1.MergeIssuesResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.MergeIssuesRequest) (*customerv1.MergeIssuesResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		n, err := h.orgs.MergeIssues(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetTarget(), m.GetNumbers())
		if err != nil {
			return nil, err
		}
		return &customerv1.MergeIssuesResponse{Data: &customerv1.MergeIssuesData{Merged: int32(n)}}, nil
	})
}

func (h monitoringRPC) SetIssueBookmark(ctx context.Context, r *connect.Request[customerv1.SetIssueBookmarkRequest]) (*connect.Response[customerv1.SetIssueBookmarkResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.SetIssueBookmarkRequest) (*customerv1.SetIssueBookmarkResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		if err := h.orgs.SetIssueBookmark(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetNumber(), m.GetBookmarked()); err != nil {
			return nil, err
		}
		return &customerv1.SetIssueBookmarkResponse{Data: &customerv1.SetIssueBookmarkData{Bookmarked: m.GetBookmarked()}}, nil
	})
}

func savedSearchToProto(x tenancy.SavedSearch) *customerv1.SavedSearch {
	f := x.Filter
	return &customerv1.SavedSearch{Id: x.ID.String(), Name: x.Name, Days: int32(x.Days), CreateTime: optTimestamp(x.CreatedAt),
		Filter: &customerv1.IssueFilter{State: f.State, Platform: f.Platform, AppVersion: f.AppVersion, Priority: f.Priority, Substatus: f.Substatus,
			Assignee: f.Assignee, Search: f.Search, Sort: f.Sort, BookmarkedOnly: f.BookmarkedOnly, VerifiedOnly: f.VerifiedOnly, Query: f.Query}}
}

func issueFilter(f *customerv1.IssueFilter) tenancy.IssueFilter {
	return tenancy.IssueFilter{State: f.GetState(), Platform: f.GetPlatform(), AppVersion: f.GetAppVersion(), Priority: f.GetPriority(),
		Substatus: f.GetSubstatus(), Assignee: f.GetAssignee(), Search: f.GetSearch(), Sort: f.GetSort(), BookmarkedOnly: f.GetBookmarkedOnly(),
		VerifiedOnly: f.GetVerifiedOnly(), Query: f.GetQuery()}
}

func (h monitoringRPC) ListSavedSearches(ctx context.Context, r *connect.Request[customerv1.ListSavedSearchesRequest]) (*connect.Response[customerv1.ListSavedSearchesResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListSavedSearchesRequest) (*customerv1.ListSavedSearchesResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		list, err := h.orgs.ListSavedSearches(ctx, tenancy.IdentityActor(me), orgID, appID)
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListSavedSearchesData{}
		for _, x := range list {
			out.Searches = append(out.Searches, savedSearchToProto(x))
		}
		return &customerv1.ListSavedSearchesResponse{Data: out}, nil
	})
}

func (h monitoringRPC) SaveSearch(ctx context.Context, r *connect.Request[customerv1.SaveSearchRequest]) (*connect.Response[customerv1.SaveSearchResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.SaveSearchRequest) (*customerv1.SaveSearchResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		x, err := h.orgs.SaveSearch(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetName(), issueFilter(m.GetFilter()), int(m.GetDays()))
		if err != nil {
			return nil, err
		}
		return &customerv1.SaveSearchResponse{Data: &customerv1.SaveSearchData{Search: savedSearchToProto(x)}}, nil
	})
}

func (h monitoringRPC) DeleteSavedSearch(ctx context.Context, r *connect.Request[customerv1.DeleteSavedSearchRequest]) (*connect.Response[customerv1.DeleteSavedSearchResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.DeleteSavedSearchRequest) (*customerv1.DeleteSavedSearchResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		id, err := parseID(m.GetId())
		if err != nil {
			return nil, err
		}
		if err := h.orgs.DeleteSavedSearch(ctx, tenancy.IdentityActor(me), orgID, appID, id); err != nil {
			return nil, err
		}
		return &customerv1.DeleteSavedSearchResponse{Data: &customerv1.DeleteSavedSearchData{Deleted: true}}, nil
	})
}

func (h monitoringRPC) GetGroupingRules(ctx context.Context, r *connect.Request[customerv1.GetGroupingRulesRequest]) (*connect.Response[customerv1.GetGroupingRulesResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetGroupingRulesRequest) (*customerv1.GetGroupingRulesResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		rules, err := h.orgs.GroupingRules(ctx, tenancy.IdentityActor(me), orgID, appID)
		if err != nil {
			return nil, err
		}
		return &customerv1.GetGroupingRulesResponse{Data: &customerv1.GroupingRulesData{Rules: rules}}, nil
	})
}

func (h monitoringRPC) SetGroupingRules(ctx context.Context, r *connect.Request[customerv1.SetGroupingRulesRequest]) (*connect.Response[customerv1.SetGroupingRulesResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.SetGroupingRulesRequest) (*customerv1.SetGroupingRulesResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		if err := h.orgs.SetGroupingRules(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetRules()); err != nil {
			return nil, err
		}
		return &customerv1.SetGroupingRulesResponse{Data: &customerv1.GroupingRulesData{Rules: m.GetRules()}}, nil
	})
}

func (h monitoringRPC) GetScrubRules(ctx context.Context, r *connect.Request[customerv1.GetScrubRulesRequest]) (*connect.Response[customerv1.GetScrubRulesResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetScrubRulesRequest) (*customerv1.GetScrubRulesResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		rules, err := h.orgs.ScrubRules(ctx, tenancy.IdentityActor(me), orgID, appID)
		if err != nil {
			return nil, err
		}
		return &customerv1.GetScrubRulesResponse{Data: &customerv1.ScrubRulesData{Rules: rules}}, nil
	})
}

func (h monitoringRPC) SetScrubRules(ctx context.Context, r *connect.Request[customerv1.SetScrubRulesRequest]) (*connect.Response[customerv1.SetScrubRulesResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.SetScrubRulesRequest) (*customerv1.SetScrubRulesResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		if err := h.orgs.SetScrubRules(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetRules()); err != nil {
			return nil, err
		}
		return &customerv1.SetScrubRulesResponse{Data: &customerv1.ScrubRulesData{Rules: m.GetRules()}}, nil
	})
}

func (h monitoringRPC) ListSimilarIssues(ctx context.Context, r *connect.Request[customerv1.ListSimilarIssuesRequest]) (*connect.Response[customerv1.ListSimilarIssuesResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListSimilarIssuesRequest) (*customerv1.ListSimilarIssuesResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		list, err := h.orgs.SimilarIssues(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetNumber())
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListSimilarIssuesData{}
		for _, x := range list {
			out.Issues = append(out.Issues, &customerv1.SimilarIssue{Number: x.Number, Type: x.Type, Message: x.Message, Culprit: x.Culprit, State: x.State,
				Events: x.Events, LastSeenTime: optTimestamp(x.LastSeen), SameCulprit: x.SameCulprit, SameMessage: x.SameMessage})
		}
		return &customerv1.ListSimilarIssuesResponse{Data: out}, nil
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
	out := &customerv1.Issue{Number: int32(i.Number), Type: i.Type, Message: i.Message, Culprit: i.Culprit, Language: i.Language, Mechanism: i.Mechanism,
		Handled: i.Handled, Platforms: i.Platforms, State: i.State, Priority: i.Priority, Substatus: i.Substatus, AssigneeName: i.AssigneeName, Unsymbolicated: i.Unsymbolicated, Overflow: i.Overflow,
		FirstSeenTime: optTimestamp(i.FirstSeen), LastSeenTime: optTimestamp(i.LastSeen), FirstAppVersion: i.FirstAppVersion, LastAppVersion: i.LastAppVersion,
		RegressedTime: optTimestamp(i.RegressedAt), ResolvedTime: optTimestamp(i.ResolvedAt), Events: i.Events, Installations: i.Installations,
		Daily: i.Daily, TotalEvents: i.TotalEvents, ResolvedVersion: i.ResolvedVersion, IgnoreUntilTime: optTimestamp(i.IgnoreUntil),
		IgnoreEventsLeft: int32(i.IgnoreEventsLeft), IgnoreUntilEscalating: i.IgnoreUntilEscalating, Bookmarked: i.Bookmarked, ForReview: i.ForReview}
	out.Hourly = i.Hourly
	for _, v := range i.SeenBy {
		out.SeenBy = append(out.SeenBy, &customerv1.IssueViewer{IdentityId: v.IdentityID.String(), Name: v.Name, SeenTime: optTimestamp(v.At)})
	}
	if i.AssigneeID != uuid.Nil {
		out.AssigneeId = i.AssigneeID.String()
	}
	return out
}

func framesToProto(frames []monitor.Frame) []*customerv1.StackFrame {
	var out []*customerv1.StackFrame
	for _, f := range frames {
		sf := &customerv1.StackFrame{Function: f.Function, File: f.File, Module: f.Module, Line: f.Line, Column: f.Column, InApp: f.InApp, Address: f.Address}
		if c := f.Context; c != nil {
			sf.Context = &customerv1.SourceContext{Pre: c.Pre, Line: c.Line, Post: c.Post}
		}
		out = append(out, sf)
	}
	return out
}

func viewToProto(n monitor.ViewNode) *customerv1.ViewNode {
	out := &customerv1.ViewNode{Class: n.Class, Identifier: n.Identifier, X: n.X, Y: n.Y, Width: n.Width, Height: n.Height, Visible: n.Visible}
	for _, c := range n.Children {
		out.Children = append(out.Children, viewToProto(c))
	}
	return out
}

func issueEventToProto(e tenancy.IssueEvent) *customerv1.IssueEvent {
	x := e.Error
	out := &customerv1.IssueEvent{Id: e.ID.String(), Time: optTimestamp(e.Time), Platform: e.Platform, Installation: e.Installation, Verified: e.Verified,
		Handled: x.Handled != nil && *x.Handled, Mechanism: x.Mechanism, AppVersion: e.AppVersion, AppBuild: e.AppBuild, UpdateId: e.UpdateID,
		Channel: e.Channel, Sdk: e.SDK, RawTrace: x.RawTrace, Device: map[string]string{}, State: map[string]string{}, Tags: x.Tags,
		Flags: map[string]string{}, LaunchCrash: x.LaunchCrash, UserIdHash: e.UserHash}
	if x.Trace != nil {
		out.TraceId, out.SpanId = x.Trace.TraceID, x.Trace.SpanID
	}
	out.Level, out.Country = x.Level, x.Country
	for k, v := range x.Extra {
		if out.Extra == nil {
			out.Extra = map[string]string{}
		}
		out.Extra[k] = string(v)
	}
	if x.ViewHierarchy != nil {
		out.ViewHierarchy = viewToProto(*x.ViewHierarchy)
	}
	for _, f := range x.Attachments {
		out.Files = append(out.Files, &customerv1.EventFile{Id: f.ID.String(), Name: f.Name, ContentType: f.ContentType, Size: int32(f.Size), State: e.FileStates[f.ID]})
	}
	if e.SessionID != uuid.Nil {
		out.SessionId = e.SessionID.String()
	}
	for _, ex := range x.Exceptions {
		out.Exceptions = append(out.Exceptions, &customerv1.ErrorException{Type: ex.Type, Message: ex.Message, Language: ex.Language, Frames: framesToProto(ex.Frames)})
	}
	if g := x.Grouping; g != nil {
		out.Grouping = &customerv1.EventGrouping{Used: g.Used}
		for _, k := range g.Hashes {
			out.Grouping.Hashes = append(out.Grouping.Hashes, &customerv1.GroupingHash{Kind: k.Kind, Hash: k.Hash, Lines: k.Lines})
		}
	}
	for _, t := range x.Threads {
		out.Threads = append(out.Threads, &customerv1.ErrorThread{Name: t.Name, Failing: t.Failing, Language: t.Language, Frames: framesToProto(t.Frames)})
	}
	for _, raw := range x.Steps {
		if s := stepToProto(raw); s != nil {
			out.Steps = append(out.Steps, s)
		}
	}
	for k, v := range e.Device {
		out.Device[k] = jsonText(v)
	}
	out.SdkIntegrations = x.SDKIntegrations
	for group, raw := range x.Contexts {
		var m map[string]any
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		c := &customerv1.EventContext{Values: map[string]string{}}
		for k, v := range m {
			c.Values[k] = jsonText(v)
		}
		if out.Contexts == nil {
			out.Contexts = map[string]*customerv1.EventContext{}
		}
		out.Contexts[group] = c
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

func (h monitoringRPC) GetAttachedFile(ctx context.Context, r *connect.Request[customerv1.GetAttachedFileRequest]) (*connect.Response[customerv1.GetAttachedFileResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetAttachedFileRequest) (*customerv1.GetAttachedFileResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		id, err := parseID(m.GetId())
		if err != nil {
			return nil, err
		}
		f, err := h.orgs.GetAttachedFile(ctx, tenancy.IdentityActor(me), orgID, appID, id)
		if err != nil {
			return nil, err
		}
		return &customerv1.GetAttachedFileResponse{Data: &customerv1.GetAttachedFileData{Name: f.Name, ContentType: f.ContentType, Data: f.Data}}, nil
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
		From       string `json:"from"`
		Level      string `json:"level"`
		Orient     string `json:"orientation"`
	}
	if json.Unmarshal(raw, &s) != nil {
		return nil
	}
	screen := s.Name
	if s.From != "" {
		screen = s.From + " → " + s.Name
	}
	text := map[string]string{
		"screen": screen, "orientation": s.Orient, "device": s.Event, "lifecycle": s.Event, "network": s.State, "log": strings.TrimSpace(s.Severity + ": " + s.Body),
		"step": s.Body, "tap": s.Target,
		"http": fmt.Sprintf("%s %s%s → %d in %d ms", s.Method, s.Host, s.Path, s.Status, s.DurationMs),
	}[s.Type]
	return &customerv1.ErrorStep{Time: optTimestamp(time.UnixMilli(s.Time)), Type: s.Type, Text: text, Level: s.Level}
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
			out.Files = append(out.Files, &customerv1.SymbolFileInfo{Kind: f.Kind, DebugId: f.DebugID, Platform: f.Platform, AppVersion: f.AppVersion, Status: f.Status,
				RejectReason: f.RejectReason, SizeBytes: f.SizeBytes, CreateTime: optTimestamp(f.CreatedAt), ReadyTime: optTimestamp(f.ReadyAt)})
			if f.Kind == monitor.SymbolJS {
				out.Files[len(out.Files)-1].BundleSha256 = f.DebugID
			}
		}
		return &customerv1.ListSymbolFilesResponse{Data: out}, nil
	})
}

// jsonText writes a decoded JSON value as text: numbers in full, never in exponent form.
func jsonText(v any) string {
	if f, ok := v.(float64); ok {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}
