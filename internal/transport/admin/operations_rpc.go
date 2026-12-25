package admin

import (
	"context"
	"log/slog"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/sohantalukder/patchpilot/internal/domain/staffroles"
	adminv1 "github.com/sohantalukder/patchpilot/internal/gen/admin/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/admin/v1/adminv1connect"
)

// operationsRPC implements admin.v1.Operations.
type operationsRPC struct {
	roles *staffroles.Service
	log   *slog.Logger
}

var _ adminv1connect.OperationsHandler = operationsRPC{}

func (h operationsRPC) GetPlatformUsage(ctx context.Context, r *connect.Request[adminv1.GetPlatformUsageRequest]) (*connect.Response[adminv1.GetPlatformUsageResponse], error) {
	me, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	days, err := h.roles.PlatformUsage(ctx, me, int(r.Msg.GetDays()))
	if err != nil {
		return nil, staffRPC(h).rpcError(ctx, err)
	}
	out := &adminv1.GetPlatformUsageResponse{Data: &adminv1.GetPlatformUsageData{}}
	for _, d := range days {
		out.Data.Days = append(out.Data.Days, &adminv1.PlatformDay{Day: d.Day.UTC().Format(time.DateOnly), ActiveInstallations: d.ActiveInstallations,
			Apps: int32(d.Apps), Organizations: int32(d.Organizations), ComputeTime: timestamppb.New(d.ComputedAt)})
	}
	return connect.NewResponse(out), nil
}
