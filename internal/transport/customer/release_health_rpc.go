package customer

import (
	"context"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

func healthFilter(f *customerv1.HealthFilter) tenancy.HealthFilter {
	return tenancy.HealthFilter{Days: int(f.GetDays()), Platform: f.GetPlatform(), Channel: f.GetChannel()}
}

func releaseHealthToProto(h tenancy.ReleaseHealth) *customerv1.ReleaseHealth {
	return &customerv1.ReleaseHealth{Version: h.Version, Platforms: h.Platforms, Sessions: h.Sessions, Errored: h.Errored, Abnormal: h.Abnormal,
		Crashed: h.Crashed, Installations: h.Installations, CrashedInstallations: h.CrashedInstallations, Adoption: h.Adoption,
		RecentSessions: h.RecentSessions, Stage: h.Stage, NewIssues: h.NewIssues, FirstTime: optTimestamp(h.FirstAt), LastTime: optTimestamp(h.LastAt)}
}

func (h monitoringRPC) ListReleaseHealth(ctx context.Context, r *connect.Request[customerv1.ListReleaseHealthRequest]) (*connect.Response[customerv1.ListReleaseHealthResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListReleaseHealthRequest) (*customerv1.ListReleaseHealthResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		list, err := h.orgs.ListReleaseHealth(ctx, tenancy.IdentityActor(me), orgID, appID, healthFilter(m.GetFilter()))
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListReleaseHealthData{}
		for _, x := range list {
			out.Releases = append(out.Releases, releaseHealthToProto(x))
		}
		return &customerv1.ListReleaseHealthResponse{Data: out}, nil
	})
}

func (h monitoringRPC) GetReleaseHealth(ctx context.Context, r *connect.Request[customerv1.GetReleaseHealthRequest]) (*connect.Response[customerv1.GetReleaseHealthResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetReleaseHealthRequest) (*customerv1.GetReleaseHealthResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		d, err := h.orgs.GetReleaseHealth(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetVersion(), healthFilter(m.GetFilter()))
		if err != nil {
			return nil, err
		}
		out := &customerv1.GetReleaseHealthData{Release: releaseHealthToProto(d.ReleaseHealth)}
		for _, x := range d.Days {
			out.Days = append(out.Days, &customerv1.ReleaseHealthDay{Day: x.Day.Format("2006-01-02"), Sessions: x.Sessions, Errored: x.Errored, Abnormal: x.Abnormal, Crashed: x.Crashed})
		}
		for _, u := range d.Updates {
			p := &customerv1.ReleaseHealthUpdate{UpdateNumber: int32(u.UpdateNumber), Sessions: u.Sessions, Crashed: u.Crashed}
			if u.UpdateID != uuid.Nil {
				p.UpdateId = u.UpdateID.String()
			}
			out.Updates = append(out.Updates, p)
		}
		for _, i := range d.Issues {
			out.Issues = append(out.Issues, &customerv1.ReleaseHealthIssue{Number: int32(i.Number), Type: i.Type, Culprit: i.Culprit, Events: i.Events})
		}
		if d.HasDuration {
			out.DurationP50Ms, out.DurationP90Ms = &d.DurationP50, &d.DurationP90
		}
		return &customerv1.GetReleaseHealthResponse{Data: out}, nil
	})
}

func (h monitoringRPC) GetVitals(ctx context.Context, r *connect.Request[customerv1.GetVitalsRequest]) (*connect.Response[customerv1.GetVitalsResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetVitalsRequest) (*customerv1.GetVitalsResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		v, err := h.orgs.GetVitals(ctx, tenancy.IdentityActor(me), orgID, appID, tenancy.VitalsFilter{Days: int(m.GetDays()), Version: m.GetVersion(), Platform: m.GetPlatform()})
		if err != nil {
			return nil, err
		}
		out := &customerv1.GetVitalsData{}
		for _, s := range v.Starts {
			out.Starts = append(out.Starts, &customerv1.VitalStart{Op: s.Op, Version: s.Version, Count: s.Count, P50Ms: s.P50, P75Ms: s.P75, P95Ms: s.P95})
		}
		for _, s := range v.Screens {
			out.Screens = append(out.Screens, &customerv1.VitalScreen{Screen: s.Screen, Loads: s.Loads, P50Ms: s.P50, P95Ms: s.P95, Frames: s.Frames, SlowFrames: s.Slow, FrozenFrames: s.Frozen})
		}
		for _, c := range v.Calls {
			out.Calls = append(out.Calls, &customerv1.VitalCall{Host: c.Host, Description: c.Description, Calls: c.Calls, Failed: c.Failed, P50Ms: c.P50, P95Ms: c.P95})
		}
		return &customerv1.GetVitalsResponse{Data: out}, nil
	})
}
