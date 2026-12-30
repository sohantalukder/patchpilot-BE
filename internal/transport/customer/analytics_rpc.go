package customer

import (
	"context"
	"log/slog"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// analyticsRPC serves AnalyticsService (ADR-0017 §7, §9).
type analyticsRPC struct {
	orgs *tenancy.Service
	log  *slog.Logger
}

func (h analyticsRPC) rpc() organizationRPC { return organizationRPC(h) }

func (h analyticsRPC) GetAppUsage(ctx context.Context, r *connect.Request[customerv1.GetAppUsageRequest]) (*connect.Response[customerv1.GetAppUsageResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.GetAppUsageRequest) (*customerv1.GetAppUsageResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		u, err := h.orgs.GetAppUsage(ctx, tenancy.IdentityActor(me), orgID, appID, int(m.GetDays()))
		if err != nil {
			return nil, err
		}
		out := &customerv1.GetAppUsageResponse{Data: &customerv1.GetAppUsageData{ComputeTime: optTimestamp(u.ComputedAt), RetainedDays: int32(u.RetainedDays)}}
		for _, p := range u.Points {
			pt := &customerv1.UsagePoint{Day: day(p.Day), Platform: platformProto(p.Platform), Installations: int32(p.Installs)}
			if p.UpdateID != uuid.Nil {
				pt.UpdateId = p.UpdateID.String()
			}
			out.Data.Points = append(out.Data.Points, pt)
		}
		return out, nil
	})
}

func (h analyticsRPC) GetUpdateHealth(ctx context.Context, r *connect.Request[customerv1.GetUpdateHealthRequest]) (*connect.Response[customerv1.GetUpdateHealthResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.GetUpdateHealthRequest) (*customerv1.GetUpdateHealthResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		updateID, err := parseID(m.GetUpdateId())
		if err != nil {
			return nil, err
		}
		hl, err := h.orgs.GetUpdateHealth(ctx, tenancy.IdentityActor(me), orgID, appID, updateID)
		if err != nil {
			return nil, err
		}
		out := &customerv1.GetUpdateHealthResponse{Data: &customerv1.GetUpdateHealthData{ComputeTime: optTimestamp(hl.ComputedAt), MinSample: tenancy.MinHealthSample, RetainedDays: int32(hl.RetainedDays)}}
		for _, p := range hl.Points {
			out.Data.Points = append(out.Data.Points, &customerv1.FunnelPoint{Day: day(p.Day), Platform: platformProto(p.Platform),
				Downloaded: int32(p.Downloaded), DownloadFailed: int32(p.DownloadFailed), Started: int32(p.Started),
				Healthy: int32(p.Healthy), RolledBack: int32(p.RolledBack)})
		}
		return out, nil
	})
}

func (h analyticsRPC) DeleteInstallationData(ctx context.Context, r *connect.Request[customerv1.DeleteInstallationDataRequest]) (*connect.Response[customerv1.DeleteInstallationDataResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.DeleteInstallationDataRequest) (*customerv1.DeleteInstallationDataResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		n, err := h.orgs.DeleteInstallationData(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetInstallationId())
		if err != nil {
			return nil, err
		}
		return &customerv1.DeleteInstallationDataResponse{Data: &customerv1.DeleteInstallationDataData{DeletedEvents: n}}, nil
	})
}

func day(t time.Time) string { return t.UTC().Format(time.DateOnly) }

func optTimestamp(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

func (h analyticsRPC) GetAppInsights(ctx context.Context, r *connect.Request[customerv1.GetAppInsightsRequest]) (*connect.Response[customerv1.GetAppInsightsResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.GetAppInsightsRequest) (*customerv1.GetAppInsightsResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		in, err := h.orgs.GetAppInsights(ctx, tenancy.IdentityActor(me), orgID, appID, int(m.GetDays()))
		if err != nil {
			return nil, err
		}
		data := &customerv1.GetAppInsightsData{ComputeTime: optTimestamp(in.ComputedAt), RetainedDays: int32(in.RetainedDays)}
		for _, p := range in.Delivery {
			data.Delivery = append(data.Delivery, &customerv1.FunnelPoint{Day: day(p.Day), Platform: platformProto(p.Platform),
				Downloaded: int32(p.Downloaded), DownloadFailed: int32(p.DownloadFailed), Started: int32(p.Started), Healthy: int32(p.Healthy), RolledBack: int32(p.RolledBack)})
		}
		data.Runtimes = runtimesOut(in.Runtimes)
		for _, h := range in.Hours {
			data.Hours = append(data.Hours, &customerv1.HourPoint{Day: day(h.Day), Hour: int32(h.Hour), Sessions: int32(h.Sessions)})
		}
		for _, p := range in.Reach {
			data.Reach = append(data.Reach, &customerv1.ReachPoint{Day: day(p.Day), Active_7D: int32(p.Active7d), Active_28D: int32(p.Active28d), NewInstallations: int32(p.NewInst)})
		}
		for _, p := range in.RuntimePoints {
			data.RuntimePoints = append(data.RuntimePoints, &customerv1.RuntimePoint{Day: day(p.Day), RuntimeId: p.RuntimeID.String(), Installations: int32(p.Installs)})
		}
		for _, p := range in.Dimensions {
			data.Dimensions = append(data.Dimensions, &customerv1.DimensionPoint{Day: day(p.Day), Platform: platformProto(p.Platform), Dimension: p.Dimension, Value: p.Value, Installations: int32(p.Installs)})
		}
		for _, p := range in.Errors {
			data.Errors = append(data.Errors, &customerv1.ErrorPoint{Day: day(p.Day), Platform: platformProto(p.Platform), Kind: p.Kind, Error: p.Error, Installations: int32(p.Installs)})
		}
		return &customerv1.GetAppInsightsResponse{Data: data}, nil
	})
}
