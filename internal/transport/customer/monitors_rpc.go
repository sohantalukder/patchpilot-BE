package customer

import (
	"context"
	"fmt"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/platform/paging"
)

// monitorFromProto reads a monitor's fields; an ID that isn't one is an invalid argument.
func monitorFromProto(f *customerv1.MonitorFields) (tenancy.MonitorInput, error) {
	in := tenancy.MonitorInput{Name: f.GetName(), Kind: f.GetKind(), PauseDeployments: f.GetPauseDeployments(),
		QuietMinutes: int(f.GetQuietMinutes()), Muted: f.GetMuted()}
	var err error
	for _, c := range []struct {
		from []string
		to   *[]uuid.UUID
	}{{f.GetEmailTo(), &in.EmailTo}, {f.GetWebhookIds(), &in.WebhookIDs}, {f.GetSlackIds(), &in.SlackIDs}} {
		for _, s := range c.from {
			id, perr := uuid.Parse(s)
			if perr != nil {
				err = connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("%q is not an ID", s))
			}
			*c.to = append(*c.to, id)
		}
	}
	if i := f.GetIssue(); i != nil {
		in.Issue = &monitor.IssueAlert{Triggers: i.GetTriggers(), EventCount: int(i.GetEventCount()), EventHours: int(i.GetEventHours()),
			UserCount: int(i.GetUserCount()), UserDays: int(i.GetUserDays()), Priorities: i.GetPriorities(), Platform: i.GetPlatform(),
			UnhandledOnly: i.GetUnhandledOnly()}
	}
	if m := f.GetMetric(); m != nil {
		in.Metric = &monitor.MetricAlert{Dataset: m.GetDataset(), Measure: m.GetMeasure(), Query: m.GetQuery(), WindowMinutes: int(m.GetWindowMinutes()),
			Above: m.GetAbove(), Critical: m.GetCritical(), Warning: m.Warning, Resolve: m.Resolve, MinRows: int(m.GetMinRows())}
	}
	return in, err
}

func monitorToProto(m tenancy.Monitor) *customerv1.Monitor {
	f := &customerv1.MonitorFields{Name: m.Name, Kind: m.Kind, PauseDeployments: m.PauseDeployments, QuietMinutes: int32(m.QuietMinutes), Muted: m.Muted,
		EmailTo: idStrings(m.EmailTo), WebhookIds: idStrings(m.WebhookIDs), SlackIds: idStrings(m.SlackIDs)}
	if i := m.Issue; i != nil {
		f.Issue = &customerv1.IssueMonitorRule{Triggers: i.Triggers, EventCount: int32(i.EventCount), EventHours: int32(i.EventHours),
			UserCount: int32(i.UserCount), UserDays: int32(i.UserDays), Priorities: i.Priorities, Platform: i.Platform, UnhandledOnly: i.UnhandledOnly}
	}
	if a := m.Metric; a != nil {
		f.Metric = &customerv1.MetricMonitorRule{Dataset: a.Dataset, Measure: a.Measure, Query: a.Query, WindowMinutes: int32(a.WindowMinutes),
			Above: a.Above, Critical: a.Critical, Warning: a.Warning, Resolve: a.Resolve, MinRows: int32(a.MinRows)}
	}
	return &customerv1.Monitor{Id: m.ID.String(), Fields: f, Level: m.Level, LevelTime: optTimestamp(m.LevelSince), LastFiredTime: optTimestamp(m.LastFiredAt),
		Version: int32(m.Version), UpdateTime: optTimestamp(m.UpdatedAt), UpdatedBy: m.UpdatedBy}
}

func idStrings(ids []uuid.UUID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	return out
}

func targetsToProto(in []tenancy.MonitorTarget) []*customerv1.MonitorTarget {
	out := make([]*customerv1.MonitorTarget, len(in))
	for i, t := range in {
		out[i] = &customerv1.MonitorTarget{Id: t.ID.String(), Name: t.Name}
	}
	return out
}

func (h monitoringRPC) ListMonitors(ctx context.Context, r *connect.Request[customerv1.ListMonitorsRequest]) (*connect.Response[customerv1.ListMonitorsResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListMonitorsRequest) (*customerv1.ListMonitorsResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		list, err := h.orgs.ListMonitors(ctx, tenancy.IdentityActor(me), orgID, appID)
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListMonitorsData{}
		for _, x := range list {
			out.Monitors = append(out.Monitors, monitorToProto(x))
		}
		return &customerv1.ListMonitorsResponse{Data: out}, nil
	})
}

func (h monitoringRPC) GetMonitor(ctx context.Context, r *connect.Request[customerv1.GetMonitorRequest]) (*connect.Response[customerv1.GetMonitorResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetMonitorRequest) (*customerv1.GetMonitorResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		id, err := parseID(m.GetId())
		if err != nil {
			return nil, err
		}
		x, err := h.orgs.GetMonitor(ctx, tenancy.IdentityActor(me), orgID, appID, id)
		if err != nil {
			return nil, err
		}
		return &customerv1.GetMonitorResponse{Data: &customerv1.GetMonitorData{Monitor: monitorToProto(x)}}, nil
	})
}

func (h monitoringRPC) CreateMonitor(ctx context.Context, r *connect.Request[customerv1.CreateMonitorRequest]) (*connect.Response[customerv1.CreateMonitorResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.CreateMonitorRequest) (*customerv1.CreateMonitorResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		in, err := monitorFromProto(m.GetFields())
		if err != nil {
			return nil, err
		}
		x, err := h.orgs.CreateMonitor(ctx, tenancy.IdentityActor(me), orgID, appID, in)
		if err != nil {
			return nil, err
		}
		return &customerv1.CreateMonitorResponse{Data: &customerv1.CreateMonitorData{Monitor: monitorToProto(x)}}, nil
	})
}

func (h monitoringRPC) UpdateMonitor(ctx context.Context, r *connect.Request[customerv1.UpdateMonitorRequest]) (*connect.Response[customerv1.UpdateMonitorResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.UpdateMonitorRequest) (*customerv1.UpdateMonitorResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		id, err := parseID(m.GetId())
		if err != nil {
			return nil, err
		}
		in, err := monitorFromProto(m.GetFields())
		if err != nil {
			return nil, err
		}
		x, err := h.orgs.UpdateMonitor(ctx, tenancy.IdentityActor(me), orgID, appID, id, int(m.GetVersion()), in)
		if err != nil {
			return nil, err
		}
		return &customerv1.UpdateMonitorResponse{Data: &customerv1.UpdateMonitorData{Monitor: monitorToProto(x)}}, nil
	})
}

func (h monitoringRPC) DeleteMonitor(ctx context.Context, r *connect.Request[customerv1.DeleteMonitorRequest]) (*connect.Response[customerv1.DeleteMonitorResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.DeleteMonitorRequest) (*customerv1.DeleteMonitorResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		id, err := parseID(m.GetId())
		if err != nil {
			return nil, err
		}
		if err := h.orgs.DeleteMonitor(ctx, tenancy.IdentityActor(me), orgID, appID, id); err != nil {
			return nil, err
		}
		return &customerv1.DeleteMonitorResponse{Data: &customerv1.DeleteMonitorData{Deleted: true}}, nil
	})
}

func (h monitoringRPC) ListMonitorFirings(ctx context.Context, r *connect.Request[customerv1.ListMonitorFiringsRequest]) (*connect.Response[customerv1.ListMonitorFiringsResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListMonitorFiringsRequest) (*customerv1.ListMonitorFiringsResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		monitorID := uuid.Nil
		if m.GetMonitorId() != "" {
			if monitorID, err = parseID(m.GetMonitorId()); err != nil {
				return nil, err
			}
		}
		list, next, err := h.orgs.ListMonitorFirings(ctx, tenancy.IdentityActor(me), orgID, appID, monitorID,
			paging.Request{Size: m.GetPageSize(), Token: m.GetPageToken()})
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListMonitorFiringsData{NextPageToken: next}
		for _, f := range list {
			p := &customerv1.MonitorFiring{Id: f.ID.String(), MonitorId: f.MonitorID.String(), MonitorName: f.MonitorName, MonitorKind: f.Kind,
				Level: f.Level, Reason: f.Reason, Value: f.Value, IssueNumber: int32(f.IssueNumber), IssueType: f.IssueType, Sent: int32(f.Sent),
				Quiet: f.Quiet, CreateTime: optTimestamp(f.CreatedAt)}
			for _, d := range f.Paused {
				p.Paused = append(p.Paused, &customerv1.PausedDeployment{Id: d.ID.String(), Channel: d.Channel, Platform: d.Platform, UpdateNumber: int32(d.Update)})
			}
			out.Firings = append(out.Firings, p)
		}
		return &customerv1.ListMonitorFiringsResponse{Data: out}, nil
	})
}

func (h monitoringRPC) GetMonitorTargets(ctx context.Context, r *connect.Request[customerv1.GetMonitorTargetsRequest]) (*connect.Response[customerv1.GetMonitorTargetsResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetMonitorTargetsRequest) (*customerv1.GetMonitorTargetsResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		t, err := h.orgs.GetMonitorTargets(ctx, tenancy.IdentityActor(me), orgID)
		if err != nil {
			return nil, err
		}
		return &customerv1.GetMonitorTargetsResponse{Data: &customerv1.GetMonitorTargetsData{
			Members: targetsToProto(t.Members), Webhooks: targetsToProto(t.Webhooks), Slack: targetsToProto(t.Slack)}}, nil
	})
}

func slackToProto(c tenancy.SlackChannel) *customerv1.SlackChannel {
	return &customerv1.SlackChannel{Id: c.ID.String(), Name: c.Name, CreateTime: optTimestamp(c.CreatedAt)}
}

func (h webhooksRPC) ListSlackChannels(ctx context.Context, r *connect.Request[customerv1.ListSlackChannelsRequest]) (*connect.Response[customerv1.ListSlackChannelsResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListSlackChannelsRequest) (*customerv1.ListSlackChannelsResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		list, err := h.orgs.ListSlackChannels(ctx, me, orgID)
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListSlackChannelsData{}
		for _, c := range list {
			out.Channels = append(out.Channels, slackToProto(c))
		}
		return &customerv1.ListSlackChannelsResponse{Data: out}, nil
	})
}

func (h webhooksRPC) CreateSlackChannel(ctx context.Context, r *connect.Request[customerv1.CreateSlackChannelRequest]) (*connect.Response[customerv1.CreateSlackChannelResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.CreateSlackChannelRequest) (*customerv1.CreateSlackChannelResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		c, err := h.orgs.CreateSlackChannel(ctx, me, orgID, m.GetName(), m.GetUrl())
		if err != nil {
			return nil, err
		}
		return &customerv1.CreateSlackChannelResponse{Data: &customerv1.CreateSlackChannelData{Channel: slackToProto(c)}}, nil
	})
}

func (h webhooksRPC) DeleteSlackChannel(ctx context.Context, r *connect.Request[customerv1.DeleteSlackChannelRequest]) (*connect.Response[customerv1.DeleteSlackChannelResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.DeleteSlackChannelRequest) (*customerv1.DeleteSlackChannelResponse, error) {
		orgID, id, err := parseIDs(m.GetOrganizationId(), m.GetId())
		if err != nil {
			return nil, err
		}
		if err := h.orgs.DeleteSlackChannel(ctx, me, orgID, id); err != nil {
			return nil, err
		}
		return &customerv1.DeleteSlackChannelResponse{Data: &customerv1.DeleteSlackChannelData{Deleted: true}}, nil
	})
}
