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

// contactRPC implements admin.v1.ContactRequests (ADR-0033).
type contactRPC struct {
	roles *staffroles.Service
	log   *slog.Logger
}

var _ adminv1connect.ContactRequestsHandler = contactRPC{}

func (h contactRPC) fail(ctx context.Context, err error) error { return staffRPC(h).rpcError(ctx, err) }

func (h contactRPC) ListContactRequests(ctx context.Context, r *connect.Request[adminv1.ListContactRequestsRequest]) (*connect.Response[adminv1.ListContactRequestsResponse], error) {
	me, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	list, next, err := h.roles.ContactRequests(ctx, me, r.Msg.GetState(), pageOf(r.Msg))
	if err != nil {
		return nil, h.fail(ctx, err)
	}
	d := &adminv1.ListContactRequestsData{NextPageToken: next}
	for _, c := range list {
		d.Requests = append(d.Requests, contactProto(c))
	}
	return connect.NewResponse(&adminv1.ListContactRequestsResponse{Data: d}), nil
}

func (h contactRPC) GetContactRequest(ctx context.Context, r *connect.Request[adminv1.GetContactRequestRequest]) (*connect.Response[adminv1.GetContactRequestResponse], error) {
	me, id, err := callerAndTarget(ctx, r.Msg.GetRequestId())
	if err != nil {
		return nil, err
	}
	t, err := h.roles.ContactRequest(ctx, me.ID, id)
	if err != nil {
		return nil, h.fail(ctx, err)
	}
	d := &adminv1.GetContactRequestData{Request: contactProto(t.Request), Message: t.Message}
	for _, p := range t.Replies {
		d.Replies = append(d.Replies, &adminv1.ContactReply{Id: p.ID.String(), StaffName: p.StaffName, Body: p.Body,
			CreateTime: timestamppb.New(p.CreatedAt), SendTime: optionalTime(p.SentAt)})
	}
	return connect.NewResponse(&adminv1.GetContactRequestResponse{Data: d}), nil
}

func (h contactRPC) ReplyContactRequest(ctx context.Context, r *connect.Request[adminv1.ReplyContactRequestRequest]) (*connect.Response[adminv1.ReplyContactRequestResponse], error) {
	me, id, err := callerAndTarget(ctx, r.Msg.GetRequestId())
	if err != nil {
		return nil, err
	}
	reply, err := h.roles.ReplyContactRequest(ctx, me.ID, id, r.Msg.GetBody())
	if err != nil {
		return nil, h.fail(ctx, err)
	}
	return connect.NewResponse(&adminv1.ReplyContactRequestResponse{Data: &adminv1.ReplyContactRequestData{ReplyId: reply.String()}}), nil
}

func (h contactRPC) CloseContactRequest(ctx context.Context, r *connect.Request[adminv1.CloseContactRequestRequest]) (*connect.Response[adminv1.CloseContactRequestResponse], error) {
	me, id, err := callerAndTarget(ctx, r.Msg.GetRequestId())
	if err != nil {
		return nil, err
	}
	if err := h.roles.CloseContactRequest(ctx, me.ID, id); err != nil {
		return nil, h.fail(ctx, err)
	}
	return connect.NewResponse(&adminv1.CloseContactRequestResponse{Data: &adminv1.CloseContactRequestData{}}), nil
}

func contactProto(c staffroles.ContactRequest) *adminv1.ContactRequestSummary {
	return &adminv1.ContactRequestSummary{Id: c.ID.String(), Email: c.Email, Name: c.Name, Topic: c.Topic, State: c.State,
		CreateTime: timestamppb.New(c.CreatedAt), LastReplyTime: optionalTime(c.LastReplyAt), Read: c.Read, CloseTime: optionalTime(c.ClosedAt)}
}
