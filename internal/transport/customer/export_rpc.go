package customer

import (
	"context"
	"log/slog"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
	"github.com/sohantalukder/patchpilot/internal/platform/opslog"
	"github.com/sohantalukder/patchpilot/internal/transport/websession"
)

// exportRPC implements customer.v1.Exports (ADR-0025).
type exportRPC struct {
	orgs *tenancy.Service
	log  *slog.Logger
}

var _ customerv1connect.ExportsHandler = exportRPC{}

func (h exportRPC) ExportOrganization(ctx context.Context, r *connect.Request[customerv1.ExportOrganizationRequest]) (*connect.Response[customerv1.ExportOrganizationResponse], error) {
	caller, err := websession.CallerFrom(ctx)
	if err != nil {
		return nil, err
	}
	// The archive is the organization's data; staff read request logs, so it never goes there.
	opslog.OmitResponseBody(ctx)
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ExportOrganizationRequest) (*customerv1.ExportOrganizationResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		e, err := h.orgs.ExportOrganization(ctx, me, caller.Identity.AuthTime, orgID)
		if err != nil {
			return nil, err
		}
		return &customerv1.ExportOrganizationResponse{Data: &customerv1.ExportOrganizationData{FileName: e.FileName, Archive: e.Zip}}, nil
	})
}
