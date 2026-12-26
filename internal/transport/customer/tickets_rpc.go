package customer

import (
	"context"
	"log/slog"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
)

// ticketsRPC implements customer.v1.Tickets (ADR-0023).
type ticketsRPC struct {
	orgs *tenancy.Service
	log  *slog.Logger
}

var _ customerv1connect.TicketsHandler = ticketsRPC{}

func (h ticketsRPC) ListTickets(ctx context.Context, r *connect.Request[customerv1.ListTicketsRequest]) (*connect.Response[customerv1.ListTicketsResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListTicketsRequest) (*customerv1.ListTicketsResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		list, next, err := h.orgs.Tickets(ctx, me, orgID, pageOf(m))
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListTicketsResponse{Data: &customerv1.ListTicketsData{NextPageToken: next}}
		for _, t := range list {
			out.Data.Tickets = append(out.Data.Tickets, ticketSummaryProto(t))
		}
		return out, nil
	})
}

func (h ticketsRPC) GetTicket(ctx context.Context, r *connect.Request[customerv1.GetTicketRequest]) (*connect.Response[customerv1.GetTicketResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetTicketRequest) (*customerv1.GetTicketResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		t, err := h.orgs.GetTicket(ctx, me, orgID, m.GetNumber())
		if err != nil {
			return nil, err
		}
		p := &customerv1.Ticket{Summary: ticketSummaryProto(t.Summary)}
		for _, x := range t.Messages {
			msg := &customerv1.TicketMessage{Id: x.ID.String(), AuthorType: x.AuthorType, AuthorName: x.AuthorName, Body: x.Body,
				CreateTime: timestamppb.New(x.CreatedAt), Mine: x.Mine}
			for _, a := range x.Attachments {
				msg.Attachments = append(msg.Attachments, attachmentProto(a))
			}
			p.Messages = append(p.Messages, msg)
		}
		for _, g := range t.AccessRequests {
			p.AccessRequests = append(p.AccessRequests, supportGrantProto(g))
		}
		return &customerv1.GetTicketResponse{Data: &customerv1.GetTicketData{Ticket: p}}, nil
	})
}

func (h ticketsRPC) CreateTicket(ctx context.Context, r *connect.Request[customerv1.CreateTicketRequest]) (*connect.Response[customerv1.CreateTicketResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.CreateTicketRequest) (*customerv1.CreateTicketResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		n, msg, err := h.orgs.CreateTicket(ctx, me, orgID, m.GetSubject(), m.GetBody())
		if err != nil {
			return nil, err
		}
		return &customerv1.CreateTicketResponse{Data: &customerv1.CreateTicketData{Number: n, MessageId: msg.String()}}, nil
	})
}

func (h ticketsRPC) ReplyTicket(ctx context.Context, r *connect.Request[customerv1.ReplyTicketRequest]) (*connect.Response[customerv1.ReplyTicketResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ReplyTicketRequest) (*customerv1.ReplyTicketResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		msg, err := h.orgs.ReplyTicket(ctx, me, orgID, m.GetNumber(), m.GetBody())
		if err != nil {
			return nil, err
		}
		return &customerv1.ReplyTicketResponse{Data: &customerv1.ReplyTicketData{MessageId: msg.String()}}, nil
	})
}

func (h ticketsRPC) ResolveTicket(ctx context.Context, r *connect.Request[customerv1.ResolveTicketRequest]) (*connect.Response[customerv1.ResolveTicketResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ResolveTicketRequest) (*customerv1.ResolveTicketResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		if err := h.orgs.ResolveTicket(ctx, me, orgID, m.GetNumber()); err != nil {
			return nil, err
		}
		return &customerv1.ResolveTicketResponse{Data: &customerv1.ResolveTicketData{}}, nil
	})
}

func (h ticketsRPC) CreateAttachmentUpload(ctx context.Context, r *connect.Request[customerv1.CreateAttachmentUploadRequest]) (*connect.Response[customerv1.CreateAttachmentUploadResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.CreateAttachmentUploadRequest) (*customerv1.CreateAttachmentUploadResponse, error) {
		orgID, msgID, err := orgAndGrant(m.GetOrganizationId(), m.GetMessageId())
		if err != nil {
			return nil, err
		}
		up, err := h.orgs.CreateAttachmentUpload(ctx, me, orgID, m.GetNumber(), msgID, m.GetFileName(), m.GetContentType(), m.GetSha256(), m.GetSizeBytes())
		if err != nil {
			return nil, err
		}
		return &customerv1.CreateAttachmentUploadResponse{Data: &customerv1.CreateAttachmentUploadData{
			Attachment: attachmentProto(up.Attachment),
			Upload:     &customerv1.AttachmentUpload{Url: up.Upload.URL, Headers: up.Upload.Headers, ExpireTime: timestamppb.New(up.Upload.ExpiresAt)},
		}}, nil
	})
}

func (h ticketsRPC) CompleteAttachment(ctx context.Context, r *connect.Request[customerv1.CompleteAttachmentRequest]) (*connect.Response[customerv1.CompleteAttachmentResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.CompleteAttachmentRequest) (*customerv1.CompleteAttachmentResponse, error) {
		orgID, attID, err := orgAndGrant(m.GetOrganizationId(), m.GetAttachmentId())
		if err != nil {
			return nil, err
		}
		a, err := h.orgs.CompleteAttachment(ctx, me, orgID, m.GetNumber(), attID)
		if err != nil {
			return nil, err
		}
		return &customerv1.CompleteAttachmentResponse{Data: &customerv1.CompleteAttachmentData{Attachment: attachmentProto(a)}}, nil
	})
}

func (h ticketsRPC) GetAttachmentLink(ctx context.Context, r *connect.Request[customerv1.GetAttachmentLinkRequest]) (*connect.Response[customerv1.GetAttachmentLinkResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetAttachmentLinkRequest) (*customerv1.GetAttachmentLinkResponse, error) {
		orgID, attID, err := orgAndGrant(m.GetOrganizationId(), m.GetAttachmentId())
		if err != nil {
			return nil, err
		}
		url, expires, err := h.orgs.AttachmentLink(ctx, me, orgID, m.GetNumber(), attID)
		if err != nil {
			return nil, err
		}
		return &customerv1.GetAttachmentLinkResponse{Data: &customerv1.GetAttachmentLinkData{Url: url, ExpireTime: timestamppb.New(expires)}}, nil
	})
}

func ticketSummaryProto(t tenancy.TicketSummary) *customerv1.TicketSummary {
	return &customerv1.TicketSummary{Number: t.Number, Subject: t.Subject, Status: t.Status, CreatedByName: t.CreatedByName,
		CreateTime: timestamppb.New(t.CreatedAt), UpdateTime: timestamppb.New(t.UpdatedAt), Unread: t.Unread}
}

func attachmentProto(a tenancy.TicketAttachment) *customerv1.TicketAttachment {
	return &customerv1.TicketAttachment{Id: a.ID.String(), FileName: a.FileName, SizeBytes: a.SizeBytes, ContentType: a.ContentType,
		State: a.State, RejectReason: a.RejectReason}
}

func supportGrantProto(g tenancy.SupportGrant) *customerv1.SupportGrant {
	p := &customerv1.SupportGrant{Id: g.ID.String(), StaffName: g.StaffName, Purpose: g.Purpose, Status: g.Status, RequestTime: timestamppb.New(g.RequestedAt)}
	if !g.ExpiresAt.IsZero() {
		p.ExpireTime = timestamppb.New(g.ExpiresAt)
	}
	return p
}
