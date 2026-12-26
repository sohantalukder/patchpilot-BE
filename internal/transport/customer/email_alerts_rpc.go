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

// emailAlertsRPC implements customer.v1.EmailAlerts (ADR-0026 amendment).
type emailAlertsRPC struct {
	orgs *tenancy.Service
	log  *slog.Logger
}

var _ customerv1connect.EmailAlertsHandler = emailAlertsRPC{}

func (h emailAlertsRPC) GetEmailAlerts(ctx context.Context, r *connect.Request[customerv1.GetEmailAlertsRequest]) (*connect.Response[customerv1.GetEmailAlertsResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetEmailAlertsRequest) (*customerv1.GetEmailAlertsResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		c, err := h.orgs.EmailAlerts(ctx, me, orgID)
		if err != nil {
			return nil, err
		}
		return &customerv1.GetEmailAlertsResponse{Data: emailAlertsToProto(c)}, nil
	})
}

func (h emailAlertsRPC) SetEmailAlerts(ctx context.Context, r *connect.Request[customerv1.SetEmailAlertsRequest]) (*connect.Response[customerv1.SetEmailAlertsResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.SetEmailAlertsRequest) (*customerv1.SetEmailAlertsResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		if err := h.orgs.SetEmailAlerts(ctx, me, orgID, m.GetEventTypes()); err != nil {
			return nil, err
		}
		c, err := h.orgs.EmailAlerts(ctx, me, orgID)
		if err != nil {
			return nil, err
		}
		return &customerv1.SetEmailAlertsResponse{Data: emailAlertsToProto(c)}, nil
	})
}

func emailAlertsToProto(c tenancy.EmailAlertChoice) *customerv1.EmailAlertsData {
	return &customerv1.EmailAlertsData{EventTypes: c.EventTypes, Available: c.Available}
}
