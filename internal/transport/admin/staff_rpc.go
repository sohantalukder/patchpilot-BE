package admin

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
	"github.com/sohantalukder/patchpilot/internal/domain/staffroles"
	adminv1 "github.com/sohantalukder/patchpilot/internal/gen/admin/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/admin/v1/adminv1connect"
	"github.com/sohantalukder/patchpilot/internal/transport/websession"
)

// staffRPC implements admin.v1.Staff. staffroles.Service
// authorizes every call.
type staffRPC struct {
	roles *staffroles.Service
	log   *slog.Logger
}

var _ adminv1connect.StaffHandler = staffRPC{}

var staffRoleToProto = map[staffroles.Role]adminv1.StaffRole{
	staffroles.Support:    adminv1.StaffRole_STAFF_ROLE_SUPPORT,
	staffroles.Billing:    adminv1.StaffRole_STAFF_ROLE_BILLING,
	staffroles.Operations: adminv1.StaffRole_STAFF_ROLE_OPERATIONS,
	staffroles.Security:   adminv1.StaffRole_STAFF_ROLE_SECURITY,
	staffroles.StaffAdmin: adminv1.StaffRole_STAFF_ROLE_STAFF_ADMIN,
}

func staffRoleFromProto(r adminv1.StaffRole) string {
	for k, v := range staffRoleToProto {
		if v == r {
			return string(k)
		}
	}
	return ""
}

func rolesToProto(rs []staffroles.Role) []adminv1.StaffRole {
	out := make([]adminv1.StaffRole, 0, len(rs))
	for _, r := range rs {
		out = append(out, staffRoleToProto[r])
	}
	return out
}

func (h staffRPC) ListStaff(ctx context.Context, r *connect.Request[adminv1.ListStaffRequest]) (*connect.Response[adminv1.ListStaffResponse], error) {
	me, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	staff, next, err := h.roles.ListStaff(ctx, me, pageOf(r.Msg))
	if err != nil {
		return nil, h.rpcError(ctx, err)
	}
	res := &adminv1.ListStaffResponse{Data: &adminv1.ListStaffData{NextPageToken: next}}
	for _, s := range staff {
		res.Data.Staff = append(res.Data.Staff, &adminv1.StaffMember{
			IdentityId: s.ID.String(), Email: s.Email, DisplayName: s.DisplayName,
			LastLoginTime: timestamppb.New(s.LastLoginAt), Roles: rolesToProto(s.Roles),
		})
	}
	return connect.NewResponse(res), nil
}

func (h staffRPC) GrantStaffRole(ctx context.Context, r *connect.Request[adminv1.GrantStaffRoleRequest]) (*connect.Response[adminv1.GrantStaffRoleResponse], error) {
	me, target, err := callerAndTarget(ctx, r.Msg.GetIdentityId())
	if err != nil {
		return nil, err
	}
	if err := h.roles.Grant(ctx, me.ID, me.AuthTime, target, staffRoleFromProto(r.Msg.GetRole())); err != nil {
		return nil, h.rpcError(ctx, err)
	}
	return connect.NewResponse(&adminv1.GrantStaffRoleResponse{Data: &adminv1.GrantStaffRoleData{}}), nil
}

func (h staffRPC) RevokeStaffRole(ctx context.Context, r *connect.Request[adminv1.RevokeStaffRoleRequest]) (*connect.Response[adminv1.RevokeStaffRoleResponse], error) {
	me, target, err := callerAndTarget(ctx, r.Msg.GetIdentityId())
	if err != nil {
		return nil, err
	}
	if err := h.roles.Revoke(ctx, me.ID, me.AuthTime, target, staffRoleFromProto(r.Msg.GetRole())); err != nil {
		return nil, h.rpcError(ctx, err)
	}
	return connect.NewResponse(&adminv1.RevokeStaffRoleResponse{Data: &adminv1.RevokeStaffRoleData{}}), nil
}

func (h staffRPC) EndStaffSessions(ctx context.Context, r *connect.Request[adminv1.EndStaffSessionsRequest]) (*connect.Response[adminv1.EndStaffSessionsResponse], error) {
	me, target, err := callerAndTarget(ctx, r.Msg.GetIdentityId())
	if err != nil {
		return nil, err
	}
	if err := h.roles.EndSessions(ctx, me.ID, me.AuthTime, target); err != nil {
		return nil, h.rpcError(ctx, err)
	}
	return connect.NewResponse(&adminv1.EndStaffSessionsResponse{Data: &adminv1.EndStaffSessionsData{}}), nil
}

func callerID(ctx context.Context) (uuid.UUID, error) {
	c, err := websession.CallerFrom(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	return c.Identity.ID, nil
}

func callerAndTarget(ctx context.Context, rawTarget string) (identity.Identity, uuid.UUID, error) {
	c, err := websession.CallerFrom(ctx)
	if err != nil {
		return identity.Identity{}, uuid.Nil, err
	}
	target, err := uuid.Parse(rawTarget)
	if err != nil || len(rawTarget) != 36 {
		return identity.Identity{}, uuid.Nil, connect.NewError(connect.CodeNotFound, staffroles.ErrNotFound)
	}
	return c.Identity, target, nil
}

func (h staffRPC) rpcError(ctx context.Context, err error) error {
	code := connect.CodeInternal
	switch {
	case errors.Is(err, staffroles.ErrPermissionDenied):
		code = connect.CodePermissionDenied
	case errors.Is(err, staffroles.ErrNotFound):
		code = connect.CodeNotFound
	case errors.Is(err, staffroles.ErrInvalidArgument):
		code = connect.CodeInvalidArgument
	case errors.Is(err, staffroles.ErrSelfChange), errors.Is(err, staffroles.ErrReauthRequired), errors.Is(err, staffroles.ErrSelfApproval), errors.Is(err, staffroles.ErrNotConfigured), errors.Is(err, staffroles.ErrContactClosed):
		code = connect.CodeFailedPrecondition
	case errors.Is(err, staffroles.ErrAlreadyRequested):
		code = connect.CodeAlreadyExists
	}
	if code == connect.CodeInternal {
		h.log.ErrorContext(ctx, "staff rpc failed", "error", err)
		return connect.NewError(code, errors.New("internal error"))
	}
	return connect.NewError(code, err)
}
