package customer

import (
	"context"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/platform/paging"
)

// Failed devices (insights slice 2): problems by reason, the affected installations, one installation's history.

func (h analyticsRPC) GetUpdateProblems(ctx context.Context, r *connect.Request[customerv1.GetUpdateProblemsRequest]) (*connect.Response[customerv1.GetUpdateProblemsResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.GetUpdateProblemsRequest) (*customerv1.GetUpdateProblemsResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		updateID, err := parseID(m.GetUpdateId())
		if err != nil {
			return nil, err
		}
		counts, days, err := h.orgs.GetUpdateProblems(ctx, tenancy.IdentityActor(me), orgID, appID, updateID)
		if err != nil {
			return nil, err
		}
		data := &customerv1.GetUpdateProblemsData{WindowDays: int32(days)}
		for _, c := range counts {
			data.Counts = append(data.Counts, &customerv1.ProblemCount{Problem: c.Problem, Installations: int32(c.Installations)})
		}
		return &customerv1.GetUpdateProblemsResponse{Data: data}, nil
	})
}

func (h analyticsRPC) ListProblemDevices(ctx context.Context, r *connect.Request[customerv1.ListProblemDevicesRequest]) (*connect.Response[customerv1.ListProblemDevicesResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.ListProblemDevicesRequest) (*customerv1.ListProblemDevicesResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		updateID, err := parseID(m.GetUpdateId())
		if err != nil {
			return nil, err
		}
		devices, runtimes, next, err := h.orgs.ListProblemDevices(ctx, tenancy.IdentityActor(me), orgID, appID, updateID,
			tenancy.ProblemFilter{Problem: m.GetProblem(), Prefix: m.GetInstallationPrefix()}, paging.Request{Size: m.GetPageSize(), Token: m.GetPageToken()})
		if err != nil {
			return nil, err
		}
		data := &customerv1.ListProblemDevicesData{NextPageToken: next, Runtimes: runtimesOut(runtimes)}
		for _, d := range devices {
			data.Devices = append(data.Devices, &customerv1.ProblemDevice{InstallationId: d.InstallationID, Platform: platformProto(d.Platform),
				RuntimeId: d.RuntimeID.String(), Channel: d.Channel, Problem: d.Problem, Tries: int32(d.Tries),
				FirstSeen: timestamppb.New(d.FirstSeen), LastSeen: timestamppb.New(d.LastSeen), OsVersion: d.OSVersion, SdkVersion: d.SDKVersion})
		}
		return &customerv1.ListProblemDevicesResponse{Data: data}, nil
	})
}

func (h analyticsRPC) GetInstallationTimeline(ctx context.Context, r *connect.Request[customerv1.GetInstallationTimelineRequest]) (*connect.Response[customerv1.GetInstallationTimelineResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.GetInstallationTimelineRequest) (*customerv1.GetInstallationTimelineResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		events, runtimes, truncated, days, err := h.orgs.GetInstallationTimeline(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetInstallationId())
		if err != nil {
			return nil, err
		}
		data := &customerv1.GetInstallationTimelineData{Runtimes: runtimesOut(runtimes), Truncated: truncated, WindowDays: int32(days)}
		for _, e := range events {
			ev := &customerv1.DeviceEvent{Type: e.Type, UpdateNumber: int32(e.UpdateNumber), Error: e.Error, Platform: platformProto(e.Platform),
				Channel: e.Channel, Time: timestamppb.New(e.Time), OsVersion: e.OSVersion, SdkVersion: e.SDKVersion}
			if e.RuntimeID != uuid.Nil {
				ev.RuntimeId = e.RuntimeID.String()
			}
			if e.UpdateID != uuid.Nil {
				ev.UpdateId = e.UpdateID.String()
			}
			data.Events = append(data.Events, ev)
		}
		return &customerv1.GetInstallationTimelineResponse{Data: data}, nil
	})
}

func runtimesOut(in []tenancy.RuntimeInfo) []*customerv1.RuntimeInfo {
	out := make([]*customerv1.RuntimeInfo, 0, len(in))
	for _, rt := range in {
		out = append(out, &customerv1.RuntimeInfo{Id: rt.ID.String(), Platform: platformProto(rt.Platform), FrameworkVersion: rt.FrameworkVersion, Versions: rt.Versions})
	}
	return out
}

func (h analyticsRPC) ListSilentApps(ctx context.Context, r *connect.Request[customerv1.ListSilentAppsRequest]) (*connect.Response[customerv1.ListSilentAppsResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.ListSilentAppsRequest) (*customerv1.ListSilentAppsResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		apps, err := h.orgs.ListSilentApps(ctx, tenancy.IdentityActor(me), orgID)
		if err != nil {
			return nil, err
		}
		data := &customerv1.ListSilentAppsData{}
		for _, a := range apps {
			data.Apps = append(data.Apps, &customerv1.SilentApp{AppId: a.ID.String(), Name: a.Name, LastReportTime: timestamppb.New(a.LastReport)})
		}
		return &customerv1.ListSilentAppsResponse{Data: data}, nil
	})
}
