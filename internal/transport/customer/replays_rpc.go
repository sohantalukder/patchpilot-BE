package customer

import (
	"context"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

func (h monitoringRPC) SetReplaySampleRate(ctx context.Context, r *connect.Request[customerv1.SetReplaySampleRateRequest]) (*connect.Response[customerv1.SetReplaySampleRateResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.SetReplaySampleRateRequest) (*customerv1.SetReplaySampleRateResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		if err := h.orgs.SetReplaySampleRate(ctx, tenancy.IdentityActor(me), orgID, appID, float64(m.GetRate())); err != nil {
			return nil, err
		}
		return &customerv1.SetReplaySampleRateResponse{}, nil
	})
}

func (h monitoringRPC) ListReplays(ctx context.Context, r *connect.Request[customerv1.ListReplaysRequest]) (*connect.Response[customerv1.ListReplaysResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListReplaysRequest) (*customerv1.ListReplaysResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		list, err := h.orgs.ListReplays(ctx, tenancy.IdentityActor(me), orgID, appID)
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListReplaysData{}
		for _, x := range list {
			out.Replays = append(out.Replays, &customerv1.Replay{SessionId: x.SessionID.String(), FirstSegmentTime: timestamppb.New(x.FirstAt),
				LastSegmentTime: timestamppb.New(x.LastAt), Segments: int32(x.Segments), Errors: int32(x.Errors), AppVersion: x.AppVersion,
				AppBuild: x.AppBuild, Platform: x.Platform})
		}
		return &customerv1.ListReplaysResponse{Data: out}, nil
	})
}

func (h monitoringRPC) GetReplay(ctx context.Context, r *connect.Request[customerv1.GetReplayRequest]) (*connect.Response[customerv1.GetReplayResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetReplayRequest) (*customerv1.GetReplayResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		session, err := parseID(m.GetSessionId())
		if err != nil {
			return nil, err
		}
		segs, errs, err := h.orgs.GetReplay(ctx, tenancy.IdentityActor(me), orgID, appID, session)
		if err != nil {
			return nil, err
		}
		out := &customerv1.GetReplayData{}
		for _, s := range segs {
			times := make([]int32, len(s.FrameTimes))
			for i, t := range s.FrameTimes {
				times[i] = int32(t)
			}
			out.Segments = append(out.Segments, &customerv1.ReplaySegment{Id: s.ID.String(), Segment: int32(s.Segment), Time: timestamppb.New(s.At), FrameTimes: times})
		}
		for _, e := range errs {
			out.Errors = append(out.Errors, &customerv1.SessionError{Time: timestamppb.New(e.At), Number: e.Number, Type: e.Type})
		}
		return &customerv1.GetReplayResponse{Data: out}, nil
	})
}

func (h monitoringRPC) GetReplayFrames(ctx context.Context, r *connect.Request[customerv1.GetReplayFramesRequest]) (*connect.Response[customerv1.GetReplayFramesResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetReplayFramesRequest) (*customerv1.GetReplayFramesResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		id, err := parseID(m.GetId())
		if err != nil {
			return nil, err
		}
		jpegs, err := h.orgs.GetReplayFrames(ctx, tenancy.IdentityActor(me), orgID, appID, id)
		if err != nil {
			return nil, err
		}
		return &customerv1.GetReplayFramesResponse{Data: &customerv1.GetReplayFramesData{Jpegs: jpegs}}, nil
	})
}
