package customer

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect"
	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/patchpilot/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/patchpilot/customer/v1/customerv1connect"
	"github.com/sohantalukder/patchpilot/internal/transport/websession"
)

// organizationRPC implements patchpilot.customer.v1.OrganizationService. The
// session interceptor has authenticated the caller; tenancy.Service authorizes
// every organization access.
type organizationRPC struct {
	orgs *tenancy.Service
	log  *slog.Logger
}

var _ customerv1connect.OrganizationServiceHandler = organizationRPC{}

// call resolves the caller and maps errors, so each method is just its domain call.
func call[Req, Res any](ctx context.Context, h organizationRPC, req *Req, fn func(me uuid.UUID, req *Req) (*Res, error)) (*connect.Response[Res], error) {
	caller, err := websession.CallerFrom(ctx)
	if err != nil {
		return nil, err
	}
	res, err := fn(caller.Identity.ID, req)
	if err != nil {
		if ce := new(connect.Error); errors.As(err, &ce) {
			return nil, err
		}
		return nil, rpcError(ctx, h.log, err)
	}
	return connect.NewResponse(res), nil
}

func (h organizationRPC) CreateOrganization(ctx context.Context, r *connect.Request[customerv1.CreateOrganizationRequest]) (*connect.Response[customerv1.CreateOrganizationResponse], error) {
	return call(ctx, h, r.Msg, func(me uuid.UUID, m *customerv1.CreateOrganizationRequest) (*customerv1.CreateOrganizationResponse, error) {
		org, err := h.orgs.CreateOrganization(ctx, me, m.GetName())
		if err != nil {
			return nil, err
		}
		return &customerv1.CreateOrganizationResponse{Organization: orgToProto(tenancy.MyOrganization{Organization: org, Role: authz.Owner})}, nil
	})
}

func (h organizationRPC) ListOrganizations(ctx context.Context, r *connect.Request[customerv1.ListOrganizationsRequest]) (*connect.Response[customerv1.ListOrganizationsResponse], error) {
	return call(ctx, h, r.Msg, func(me uuid.UUID, _ *customerv1.ListOrganizationsRequest) (*customerv1.ListOrganizationsResponse, error) {
		orgs, err := h.orgs.ListMyOrganizations(ctx, me)
		if err != nil {
			return nil, err
		}
		res := &customerv1.ListOrganizationsResponse{}
		for _, o := range orgs {
			res.Organizations = append(res.Organizations, orgToProto(o))
		}
		return res, nil
	})
}

func (h organizationRPC) GetOrganization(ctx context.Context, r *connect.Request[customerv1.GetOrganizationRequest]) (*connect.Response[customerv1.GetOrganizationResponse], error) {
	return call(ctx, h, r.Msg, func(me uuid.UUID, m *customerv1.GetOrganizationRequest) (*customerv1.GetOrganizationResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		org, err := h.orgs.GetOrganization(ctx, me, orgID)
		if err != nil {
			return nil, err
		}
		return &customerv1.GetOrganizationResponse{Organization: orgToProto(org)}, nil
	})
}

func (h organizationRPC) RenameOrganization(ctx context.Context, r *connect.Request[customerv1.RenameOrganizationRequest]) (*connect.Response[customerv1.RenameOrganizationResponse], error) {
	return call(ctx, h, r.Msg, func(me uuid.UUID, m *customerv1.RenameOrganizationRequest) (*customerv1.RenameOrganizationResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		if _, err := h.orgs.RenameOrganization(ctx, me, orgID, m.GetName()); err != nil {
			return nil, err
		}
		org, err := h.orgs.GetOrganization(ctx, me, orgID)
		if err != nil {
			return nil, err
		}
		return &customerv1.RenameOrganizationResponse{Organization: orgToProto(org)}, nil
	})
}

func (h organizationRPC) ListMembers(ctx context.Context, r *connect.Request[customerv1.ListMembersRequest]) (*connect.Response[customerv1.ListMembersResponse], error) {
	return call(ctx, h, r.Msg, func(me uuid.UUID, m *customerv1.ListMembersRequest) (*customerv1.ListMembersResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		members, err := h.orgs.ListMembers(ctx, me, orgID)
		if err != nil {
			return nil, err
		}
		res := &customerv1.ListMembersResponse{}
		for _, x := range members {
			res.Members = append(res.Members, memberToProto(x))
		}
		return res, nil
	})
}

func (h organizationRPC) ChangeMemberRole(ctx context.Context, r *connect.Request[customerv1.ChangeMemberRoleRequest]) (*connect.Response[customerv1.ChangeMemberRoleResponse], error) {
	return call(ctx, h, r.Msg, func(me uuid.UUID, m *customerv1.ChangeMemberRoleRequest) (*customerv1.ChangeMemberRoleResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		memberID, err := parseID(m.GetMemberId())
		if err != nil {
			return nil, err
		}
		return &customerv1.ChangeMemberRoleResponse{}, h.orgs.ChangeMemberRole(ctx, me, orgID, memberID, roleFromProto(m.GetRole()))
	})
}

func (h organizationRPC) RemoveMember(ctx context.Context, r *connect.Request[customerv1.RemoveMemberRequest]) (*connect.Response[customerv1.RemoveMemberResponse], error) {
	return call(ctx, h, r.Msg, func(me uuid.UUID, m *customerv1.RemoveMemberRequest) (*customerv1.RemoveMemberResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		memberID, err := parseID(m.GetMemberId())
		if err != nil {
			return nil, err
		}
		return &customerv1.RemoveMemberResponse{}, h.orgs.RemoveMember(ctx, me, orgID, memberID)
	})
}

func (h organizationRPC) CreateInvitation(ctx context.Context, r *connect.Request[customerv1.CreateInvitationRequest]) (*connect.Response[customerv1.CreateInvitationResponse], error) {
	return call(ctx, h, r.Msg, func(me uuid.UUID, m *customerv1.CreateInvitationRequest) (*customerv1.CreateInvitationResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		inv, err := h.orgs.CreateInvitation(ctx, me, orgID, m.GetEmail(), roleFromProto(m.GetRole()))
		if err != nil {
			return nil, err
		}
		return &customerv1.CreateInvitationResponse{Invitation: invitationToProto(inv.Invitation), Token: inv.Token}, nil
	})
}

func (h organizationRPC) ListInvitations(ctx context.Context, r *connect.Request[customerv1.ListInvitationsRequest]) (*connect.Response[customerv1.ListInvitationsResponse], error) {
	return call(ctx, h, r.Msg, func(me uuid.UUID, m *customerv1.ListInvitationsRequest) (*customerv1.ListInvitationsResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		invs, err := h.orgs.ListInvitations(ctx, me, orgID)
		if err != nil {
			return nil, err
		}
		res := &customerv1.ListInvitationsResponse{}
		for _, i := range invs {
			res.Invitations = append(res.Invitations, invitationToProto(i))
		}
		return res, nil
	})
}

func (h organizationRPC) RevokeInvitation(ctx context.Context, r *connect.Request[customerv1.RevokeInvitationRequest]) (*connect.Response[customerv1.RevokeInvitationResponse], error) {
	return call(ctx, h, r.Msg, func(me uuid.UUID, m *customerv1.RevokeInvitationRequest) (*customerv1.RevokeInvitationResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		invID, err := parseID(m.GetInvitationId())
		if err != nil {
			return nil, err
		}
		return &customerv1.RevokeInvitationResponse{}, h.orgs.RevokeInvitation(ctx, me, orgID, invID)
	})
}

func (h organizationRPC) AcceptInvitation(ctx context.Context, r *connect.Request[customerv1.AcceptInvitationRequest]) (*connect.Response[customerv1.AcceptInvitationResponse], error) {
	return call(ctx, h, r.Msg, func(me uuid.UUID, m *customerv1.AcceptInvitationRequest) (*customerv1.AcceptInvitationResponse, error) {
		org, err := h.orgs.AcceptInvitation(ctx, me, m.GetToken())
		if err != nil {
			return nil, err
		}
		return &customerv1.AcceptInvitationResponse{Organization: orgToProto(org)}, nil
	})
}

func (h organizationRPC) ListAuditEvents(ctx context.Context, r *connect.Request[customerv1.ListAuditEventsRequest]) (*connect.Response[customerv1.ListAuditEventsResponse], error) {
	return call(ctx, h, r.Msg, func(me uuid.UUID, m *customerv1.ListAuditEventsRequest) (*customerv1.ListAuditEventsResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		events, err := h.orgs.ListAuditEvents(ctx, me, orgID, m.GetPageSize())
		if err != nil {
			return nil, err
		}
		res := &customerv1.ListAuditEventsResponse{}
		for _, e := range events {
			res.Events = append(res.Events, auditToProto(e))
		}
		return res, nil
	})
}
