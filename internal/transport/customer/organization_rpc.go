package customer

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/transport/websession"
)

// organizationRPC implements customer.v1.Organizations. The
// session interceptor has authenticated the caller; tenancy.Service authorizes
// every organization access.
type organizationRPC struct {
	orgs *tenancy.Service
	log  *slog.Logger
}

var _ customerv1connect.OrganizationsHandler = organizationRPC{}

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
		return &customerv1.CreateOrganizationResponse{Data: &customerv1.CreateOrganizationData{Organization: orgToProto(tenancy.MyOrganization{Organization: org, Role: authz.Owner})}}, nil
	})
}

func (h organizationRPC) ListOrganizations(ctx context.Context, r *connect.Request[customerv1.ListOrganizationsRequest]) (*connect.Response[customerv1.ListOrganizationsResponse], error) {
	return call(ctx, h, r.Msg, func(me uuid.UUID, _ *customerv1.ListOrganizationsRequest) (*customerv1.ListOrganizationsResponse, error) {
		orgs, next, err := h.orgs.ListMyOrganizations(ctx, me, pageOf(r.Msg))
		if err != nil {
			return nil, err
		}
		res := &customerv1.ListOrganizationsResponse{Data: &customerv1.ListOrganizationsData{NextPageToken: next}}
		for _, o := range orgs {
			res.Data.Organizations = append(res.Data.Organizations, orgToProto(o))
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
		return &customerv1.GetOrganizationResponse{Data: &customerv1.GetOrganizationData{Organization: orgToProto(org)}}, nil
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
		return &customerv1.RenameOrganizationResponse{Data: &customerv1.RenameOrganizationData{Organization: orgToProto(org)}}, nil
	})
}

func (h organizationRPC) DeleteOrganization(ctx context.Context, r *connect.Request[customerv1.DeleteOrganizationRequest]) (*connect.Response[customerv1.DeleteOrganizationResponse], error) {
	return call(ctx, h, r.Msg, func(me uuid.UUID, m *customerv1.DeleteOrganizationRequest) (*customerv1.DeleteOrganizationResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		at, err := h.orgs.DeleteOrganization(ctx, me, orgID, m.GetConfirmName())
		if err != nil {
			return nil, err
		}
		return &customerv1.DeleteOrganizationResponse{Data: &customerv1.DeleteOrganizationData{DeleteTime: timestamppb.New(at)}}, nil
	})
}

func (h organizationRPC) RestoreOrganization(ctx context.Context, r *connect.Request[customerv1.RestoreOrganizationRequest]) (*connect.Response[customerv1.RestoreOrganizationResponse], error) {
	return call(ctx, h, r.Msg, func(me uuid.UUID, m *customerv1.RestoreOrganizationRequest) (*customerv1.RestoreOrganizationResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		if err := h.orgs.RestoreOrganization(ctx, me, orgID); err != nil {
			return nil, err
		}
		org, err := h.orgs.GetOrganization(ctx, me, orgID)
		if err != nil {
			return nil, err
		}
		return &customerv1.RestoreOrganizationResponse{Data: &customerv1.RestoreOrganizationData{Organization: orgToProto(org)}}, nil
	})
}

func (h organizationRPC) ListMembers(ctx context.Context, r *connect.Request[customerv1.ListMembersRequest]) (*connect.Response[customerv1.ListMembersResponse], error) {
	return call(ctx, h, r.Msg, func(me uuid.UUID, m *customerv1.ListMembersRequest) (*customerv1.ListMembersResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		members, next, err := h.orgs.ListMembers(ctx, me, orgID, pageOf(m))
		if err != nil {
			return nil, err
		}
		res := &customerv1.ListMembersResponse{Data: &customerv1.ListMembersData{NextPageToken: next}}
		for _, x := range members {
			res.Data.Members = append(res.Data.Members, memberToProto(x))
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
		return &customerv1.ChangeMemberRoleResponse{Data: &customerv1.ChangeMemberRoleData{}}, h.orgs.ChangeMemberRole(ctx, me, orgID, memberID, roleFromProto(m.GetRole()))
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
		return &customerv1.RemoveMemberResponse{Data: &customerv1.RemoveMemberData{}}, h.orgs.RemoveMember(ctx, me, orgID, memberID)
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
		return &customerv1.CreateInvitationResponse{Data: &customerv1.CreateInvitationData{Invitation: invitationToProto(inv.Invitation), Token: inv.Token}}, nil
	})
}

func (h organizationRPC) ListInvitations(ctx context.Context, r *connect.Request[customerv1.ListInvitationsRequest]) (*connect.Response[customerv1.ListInvitationsResponse], error) {
	return call(ctx, h, r.Msg, func(me uuid.UUID, m *customerv1.ListInvitationsRequest) (*customerv1.ListInvitationsResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		invs, next, err := h.orgs.ListInvitations(ctx, me, orgID, pageOf(m))
		if err != nil {
			return nil, err
		}
		res := &customerv1.ListInvitationsResponse{Data: &customerv1.ListInvitationsData{NextPageToken: next}}
		for _, i := range invs {
			res.Data.Invitations = append(res.Data.Invitations, invitationToProto(i))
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
		return &customerv1.RevokeInvitationResponse{Data: &customerv1.RevokeInvitationData{}}, h.orgs.RevokeInvitation(ctx, me, orgID, invID)
	})
}

func (h organizationRPC) AcceptInvitation(ctx context.Context, r *connect.Request[customerv1.AcceptInvitationRequest]) (*connect.Response[customerv1.AcceptInvitationResponse], error) {
	return call(ctx, h, r.Msg, func(me uuid.UUID, m *customerv1.AcceptInvitationRequest) (*customerv1.AcceptInvitationResponse, error) {
		org, err := h.orgs.AcceptInvitation(ctx, me, m.GetToken())
		if err != nil {
			return nil, err
		}
		return &customerv1.AcceptInvitationResponse{Data: &customerv1.AcceptInvitationData{Organization: orgToProto(org)}}, nil
	})
}

func (h organizationRPC) ListAuditEvents(ctx context.Context, r *connect.Request[customerv1.ListAuditEventsRequest]) (*connect.Response[customerv1.ListAuditEventsResponse], error) {
	return call(ctx, h, r.Msg, func(me uuid.UUID, m *customerv1.ListAuditEventsRequest) (*customerv1.ListAuditEventsResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		page, err := h.orgs.ListAuditEvents(ctx, me, orgID, paging.Request{Size: m.GetPageSize(), Token: m.GetPageToken(), Search: m.GetSearch()})
		if err != nil {
			return nil, err
		}
		res := &customerv1.ListAuditEventsResponse{Data: &customerv1.ListAuditEventsData{NextPageToken: page.NextPageToken}}
		for _, e := range page.Events {
			res.Data.Events = append(res.Data.Events, auditToProto(e))
		}
		return res, nil
	})
}
