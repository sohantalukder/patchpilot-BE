package customer

import (
	"context"
	"log/slog"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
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
		SdkSeenTime: optTimestamp(s.SDKSeenAt), TestErrorTime: optTimestamp(s.TestErrorAt)}
	if !s.FirstRecordDay.IsZero() {
		out.FirstRecordDay = day(s.FirstRecordDay)
	}
	return out
}
