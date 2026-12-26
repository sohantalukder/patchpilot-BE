package admin

import (
	"context"
	"log/slog"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/sohantalukder/patchpilot/internal/domain/staffroles"
	adminv1 "github.com/sohantalukder/patchpilot/internal/gen/admin/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/admin/v1/adminv1connect"
)

// auditRPC implements admin.v1.Audit (P9.3).
type auditRPC struct {
	roles *staffroles.Service
	log   *slog.Logger
}

var _ adminv1connect.AuditHandler = auditRPC{}

func (h auditRPC) ListStaffAudit(ctx context.Context, r *connect.Request[adminv1.ListStaffAuditRequest]) (*connect.Response[adminv1.ListStaffAuditResponse], error) {
	me, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	events, next, err := h.roles.Audit(ctx, me, pageOf(r.Msg))
	if err != nil {
		return nil, staffRPC(h).rpcError(ctx, err)
	}
	out := &adminv1.ListStaffAuditResponse{Data: &adminv1.ListStaffAuditData{NextPageToken: next}}
	for _, e := range events {
		p := &adminv1.StaffAuditEvent{Id: e.ID.String(), OccurTime: timestamppb.New(e.OccurredAt), ActorName: e.ActorName, Action: e.Action,
			Outcome: e.Outcome, TargetType: e.TargetType, RequestId: e.RequestID}
		if e.TargetID != uuid.Nil {
			p.TargetId = e.TargetID.String()
		}
		out.Data.Events = append(out.Data.Events, p)
	}
	return connect.NewResponse(out), nil
}
