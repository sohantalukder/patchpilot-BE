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

// ticketsRPC implements admin.v1.Tickets (ADR-0023).
type ticketsRPC struct {
	roles *staffroles.Service
	log   *slog.Logger
}

var _ adminv1connect.TicketsHandler = ticketsRPC{}

func (h ticketsRPC) fail(ctx context.Context, err error) error { return staffRPC(h).rpcError(ctx, err) }

func (h ticketsRPC) ListTickets(ctx context.Context, r *connect.Request[adminv1.ListTicketsRequest]) (*connect.Response[adminv1.ListTicketsResponse], error) {
	me, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	list, people, next, err := h.roles.Tickets(ctx, me, r.Msg.GetStatus(), r.Msg.GetAssignee(), pageOf(r.Msg))
	if err != nil {
		return nil, h.fail(ctx, err)
	}
	d := &adminv1.ListTicketsData{NextPageToken: next}
	for _, t := range list {
		d.Tickets = append(d.Tickets, staffTicketProto(t))
	}
	for _, p := range people {
		d.Assignees = append(d.Assignees, &adminv1.SupportPerson{Id: p.ID.String(), Name: p.Name})
	}
	return connect.NewResponse(&adminv1.ListTicketsResponse{Data: d}), nil
}

func (h ticketsRPC) GetTicket(ctx context.Context, r *connect.Request[adminv1.GetTicketRequest]) (*connect.Response[adminv1.GetTicketResponse], error) {
	me, id, err := callerAndTarget(ctx, r.Msg.GetTicketId())
	if err != nil {
		return nil, err
	}
	t, err := h.roles.Ticket(ctx, me.ID, id)
	if err != nil {
		return nil, h.fail(ctx, err)
	}
	d := &adminv1.GetTicketData{Ticket: staffTicketProto(t.Ticket)}
	for _, m := range t.Messages {
		msg := &adminv1.TicketMessage{Id: m.ID.String(), AuthorType: m.AuthorType, AuthorName: m.AuthorName, Body: m.Body, CreateTime: timestamppb.New(m.CreatedAt)}
		for _, a := range m.Attachments {
			msg.Attachments = append(msg.Attachments, &adminv1.TicketAttachment{Id: a.ID.String(), FileName: a.FileName, SizeBytes: a.SizeBytes,
				ContentType: a.ContentType, State: a.State, RejectReason: a.RejectReason})
		}
		d.Messages = append(d.Messages, msg)
	}
	for _, g := range t.AccessRequests {
		d.AccessRequests = append(d.AccessRequests, grantProto(g))
	}
	return connect.NewResponse(&adminv1.GetTicketResponse{Data: d}), nil
}

func (h ticketsRPC) ReplyTicket(ctx context.Context, r *connect.Request[adminv1.ReplyTicketRequest]) (*connect.Response[adminv1.ReplyTicketResponse], error) {
	me, id, err := callerAndTarget(ctx, r.Msg.GetTicketId())
	if err != nil {
		return nil, err
	}
	msg, err := h.roles.ReplyTicket(ctx, me.ID, id, r.Msg.GetBody())
	if err != nil {
		return nil, h.fail(ctx, err)
	}
	return connect.NewResponse(&adminv1.ReplyTicketResponse{Data: &adminv1.ReplyTicketData{MessageId: msg.String()}}), nil
}

func (h ticketsRPC) SetTicketStatus(ctx context.Context, r *connect.Request[adminv1.SetTicketStatusRequest]) (*connect.Response[adminv1.SetTicketStatusResponse], error) {
	me, id, err := callerAndTarget(ctx, r.Msg.GetTicketId())
	if err != nil {
		return nil, err
	}
	if err := h.roles.SetTicketStatus(ctx, me.ID, id, r.Msg.GetStatus()); err != nil {
		return nil, h.fail(ctx, err)
	}
	return connect.NewResponse(&adminv1.SetTicketStatusResponse{Data: &adminv1.SetTicketStatusData{}}), nil
}

func (h ticketsRPC) AssignTicket(ctx context.Context, r *connect.Request[adminv1.AssignTicketRequest]) (*connect.Response[adminv1.AssignTicketResponse], error) {
	me, id, err := callerAndTarget(ctx, r.Msg.GetTicketId())
	if err != nil {
		return nil, err
	}
	assignee := uuid.Nil
	if raw := r.Msg.GetAssigneeId(); raw != "" {
		if _, assignee, err = callerAndTarget(ctx, raw); err != nil {
			return nil, err
		}
	}
	if err := h.roles.AssignTicket(ctx, me.ID, id, assignee); err != nil {
		return nil, h.fail(ctx, err)
	}
	return connect.NewResponse(&adminv1.AssignTicketResponse{Data: &adminv1.AssignTicketData{}}), nil
}

func (h ticketsRPC) GetAttachmentLink(ctx context.Context, r *connect.Request[adminv1.GetAttachmentLinkRequest]) (*connect.Response[adminv1.GetAttachmentLinkResponse], error) {
	me, id, err := callerAndTarget(ctx, r.Msg.GetTicketId())
	if err != nil {
		return nil, err
	}
	_, att, err := callerAndTarget(ctx, r.Msg.GetAttachmentId())
	if err != nil {
		return nil, err
	}
	url, expires, err := h.roles.AttachmentLink(ctx, me.ID, id, att)
	if err != nil {
		return nil, h.fail(ctx, err)
	}
	return connect.NewResponse(&adminv1.GetAttachmentLinkResponse{Data: &adminv1.GetAttachmentLinkData{Url: url, ExpireTime: timestamppb.New(expires)}}), nil
}

func (h ticketsRPC) RequestTicketAccess(ctx context.Context, r *connect.Request[adminv1.RequestTicketAccessRequest]) (*connect.Response[adminv1.RequestTicketAccessResponse], error) {
	me, id, err := callerAndTarget(ctx, r.Msg.GetTicketId())
	if err != nil {
		return nil, err
	}
	g, err := h.roles.RequestTicketAccess(ctx, me.ID, id)
	if err != nil {
		return nil, h.fail(ctx, err)
	}
	return connect.NewResponse(&adminv1.RequestTicketAccessResponse{Data: &adminv1.RequestTicketAccessData{Grant: grantProto(g)}}), nil
}

func staffTicketProto(t staffroles.Ticket) *adminv1.TicketSummary {
	p := &adminv1.TicketSummary{Id: t.ID.String(), OrganizationId: t.OrgID.String(), OrganizationName: t.OrgName, Number: t.Number,
		Subject: t.Subject, Status: t.Status, CreatedByName: t.CreatedByName, AssigneeName: t.AssigneeName,
		CreateTime: timestamppb.New(t.CreatedAt), UpdateTime: timestamppb.New(t.UpdatedAt)}
	if t.AssigneeID != uuid.Nil {
		p.AssigneeId = t.AssigneeID.String()
	}
	return p
}
