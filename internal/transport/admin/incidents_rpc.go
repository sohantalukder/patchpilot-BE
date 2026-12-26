package admin

import (
	"context"
	"log/slog"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/sohantalukder/patchpilot/internal/domain/staffroles"
	adminv1 "github.com/sohantalukder/patchpilot/internal/gen/admin/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/admin/v1/adminv1connect"
)

// incidentsRPC implements admin.v1.Incidents (ADR-0021).
type incidentsRPC struct {
	roles *staffroles.Service
	log   *slog.Logger
}

var _ adminv1connect.IncidentsHandler = incidentsRPC{}

func (h incidentsRPC) fail(ctx context.Context, err error) error {
	return staffRPC(h).rpcError(ctx, err)
}

func (h incidentsRPC) HoldDeployment(ctx context.Context, r *connect.Request[adminv1.HoldDeploymentRequest]) (*connect.Response[adminv1.HoldDeploymentResponse], error) {
	me, org, err := callerAndTarget(ctx, r.Msg.GetOrganizationId())
	if err != nil {
		return nil, err
	}
	_, dep, err := callerAndTarget(ctx, r.Msg.GetDeploymentId())
	if err != nil {
		return nil, err
	}
	id, err := h.roles.HoldDeployment(ctx, me.ID, org, dep, r.Msg.GetReason())
	if err != nil {
		return nil, h.fail(ctx, err)
	}
	return connect.NewResponse(&adminv1.HoldDeploymentResponse{Data: &adminv1.HoldDeploymentData{HoldId: id.String()}}), nil
}

func (h incidentsRPC) ReleaseHold(ctx context.Context, r *connect.Request[adminv1.ReleaseHoldRequest]) (*connect.Response[adminv1.ReleaseHoldResponse], error) {
	me, id, err := callerAndTarget(ctx, r.Msg.GetHoldId())
	if err != nil {
		return nil, err
	}
	if err := h.roles.ReleaseHold(ctx, me.ID, id, r.Msg.GetNote()); err != nil {
		return nil, h.fail(ctx, err)
	}
	return connect.NewResponse(&adminv1.ReleaseHoldResponse{Data: &adminv1.ReleaseHoldData{}}), nil
}

func (h incidentsRPC) ListHolds(ctx context.Context, r *connect.Request[adminv1.ListHoldsRequest]) (*connect.Response[adminv1.ListHoldsResponse], error) {
	me, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	holds, next, err := h.roles.Holds(ctx, me, pageOf(r.Msg))
	if err != nil {
		return nil, h.fail(ctx, err)
	}
	out := &adminv1.ListHoldsResponse{Data: &adminv1.ListHoldsData{NextPageToken: next}}
	for _, x := range holds {
		out.Data.Holds = append(out.Data.Holds, &adminv1.DeploymentHold{Id: x.ID.String(), OrganizationId: x.OrgID.String(), DeploymentId: x.DeploymentID.String(),
			StaffName: x.StaffName, Reason: x.Reason, HoldTime: timestamppb.New(x.HeldAt), ReleaseTime: optionalTime(x.ReleasedAt), ReleaseNote: x.ReleaseNote})
	}
	return connect.NewResponse(out), nil
}
