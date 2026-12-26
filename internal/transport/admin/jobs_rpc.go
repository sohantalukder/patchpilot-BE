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

// jobsRPC implements admin.v1.Jobs (P9.4).
type jobsRPC struct {
	roles *staffroles.Service
	log   *slog.Logger
}

var _ adminv1connect.JobsHandler = jobsRPC{}

func (h jobsRPC) ListFailedJobs(ctx context.Context, r *connect.Request[adminv1.ListFailedJobsRequest]) (*connect.Response[adminv1.ListFailedJobsResponse], error) {
	me, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	jobs, next, err := h.roles.FailedJobs(ctx, me, pageOf(r.Msg))
	if err != nil {
		return nil, staffRPC(h).rpcError(ctx, err)
	}
	out := &adminv1.ListFailedJobsResponse{Data: &adminv1.ListFailedJobsData{NextPageToken: next}}
	for _, j := range jobs {
		out.Data.Jobs = append(out.Data.Jobs, &adminv1.FailedJob{Id: j.ID, Kind: j.Kind, State: j.State, Attempt: int32(j.Attempt), MaxAttempts: int32(j.MaxAttempts),
			LastError: j.LastError, CreateTime: timestamppb.New(j.CreatedAt), FinishTime: optionalTime(j.FinishedAt)})
	}
	return connect.NewResponse(out), nil
}

func (h jobsRPC) RetryJob(ctx context.Context, r *connect.Request[adminv1.RetryJobRequest]) (*connect.Response[adminv1.RetryJobResponse], error) {
	me, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.roles.RetryJob(ctx, me, r.Msg.GetId()); err != nil {
		return nil, staffRPC(h).rpcError(ctx, err)
	}
	return connect.NewResponse(&adminv1.RetryJobResponse{Data: &adminv1.RetryJobData{}}), nil
}
