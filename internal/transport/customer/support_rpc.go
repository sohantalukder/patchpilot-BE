package customer

import (
	"context"
	"log/slog"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
	"github.com/sohantalukder/patchpilot/internal/transport/websession"
)

// supportRPC implements customer.v1.Support (ADR-0020).
type supportRPC struct {
	orgs *tenancy.Service
	log  *slog.Logger
}

var _ customerv1connect.SupportHandler = supportRPC{}

func (h supportRPC) ListGrants(ctx context.Context, r *connect.Request[customerv1.ListGrantsRequest]) (*connect.Response[customerv1.ListGrantsResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListGrantsRequest) (*customerv1.ListGrantsResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		grants, err := h.orgs.SupportGrants(ctx, me, orgID)
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListGrantsResponse{Data: &customerv1.ListGrantsData{}}
		for _, g := range grants {
			p := &customerv1.SupportGrant{Id: g.ID.String(), StaffName: g.StaffName, Purpose: g.Purpose, Status: g.Status, RequestTime: timestamppb.New(g.RequestedAt)}
			if !g.ExpiresAt.IsZero() {
				p.ExpireTime = timestamppb.New(g.ExpiresAt)
			}
			out.Data.Grants = append(out.Data.Grants, p)
		}
		return out, nil
	})
}

func (h supportRPC) ApproveGrant(ctx context.Context, r *connect.Request[customerv1.ApproveGrantRequest]) (*connect.Response[customerv1.ApproveGrantResponse], error) {
	caller, err := websession.CallerFrom(ctx)
	if err != nil {
		return nil, err
	}
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ApproveGrantRequest) (*customerv1.ApproveGrantResponse, error) {
		orgID, grantID, err := orgAndGrant(m.GetOrganizationId(), m.GetGrantId())
		if err != nil {
			return nil, err
		}
		if err := h.orgs.ApproveSupportGrant(ctx, me, caller.Identity.AuthTime, orgID, grantID, int(m.GetHours())); err != nil {
			return nil, err
		}
		return &customerv1.ApproveGrantResponse{Data: &customerv1.ApproveGrantData{}}, nil
	})
}

func (h supportRPC) DeclineGrant(ctx context.Context, r *connect.Request[customerv1.DeclineGrantRequest]) (*connect.Response[customerv1.DeclineGrantResponse], error) {
	caller, err := websession.CallerFrom(ctx)
	if err != nil {
		return nil, err
	}
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.DeclineGrantRequest) (*customerv1.DeclineGrantResponse, error) {
		orgID, grantID, err := orgAndGrant(m.GetOrganizationId(), m.GetGrantId())
		if err != nil {
			return nil, err
		}
		if err := h.orgs.DeclineSupportGrant(ctx, me, caller.Identity.AuthTime, orgID, grantID); err != nil {
			return nil, err
		}
		return &customerv1.DeclineGrantResponse{Data: &customerv1.DeclineGrantData{}}, nil
	})
}

func (h supportRPC) RevokeGrant(ctx context.Context, r *connect.Request[customerv1.RevokeGrantRequest]) (*connect.Response[customerv1.RevokeGrantResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.RevokeGrantRequest) (*customerv1.RevokeGrantResponse, error) {
		orgID, grantID, err := orgAndGrant(m.GetOrganizationId(), m.GetGrantId())
		if err != nil {
			return nil, err
		}
		if err := h.orgs.RevokeSupportGrant(ctx, me, orgID, grantID); err != nil {
			return nil, err
		}
		return &customerv1.RevokeGrantResponse{Data: &customerv1.RevokeGrantData{}}, nil
	})
}

func orgAndGrant(rawOrg, rawGrant string) (uuid.UUID, uuid.UUID, error) {
	orgID, err := parseID(rawOrg)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	grantID, err := parseID(rawGrant)
	return orgID, grantID, err
}
