package staffroles

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/sohantalukder/patchpilot/internal/domain/tickets"
	"github.com/sohantalukder/patchpilot/internal/platform/notify"
	"github.com/sohantalukder/patchpilot/internal/platform/objstore"
	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/store/staffstore"
)

// ErrNotConfigured means admin-api has no storage for attachment downloads.
var ErrNotConfigured = errors.New("attachment downloads are not configured for the staff API")

// ticketStaff answer tickets (ADR-0023).
var ticketStaff = []Role{Support}

// Ticket is a ticket in the support inbox.
type Ticket struct {
	ID, OrgID                      uuid.UUID
	OrgName                        string
	Number                         int32
	Subject, Status, CreatedByName string
	AssigneeID                     uuid.UUID // Nil when nobody is assigned
	AssigneeName                   string
	CreatedAt, UpdatedAt           time.Time
}

// TicketAttachment is a file on a message.
type TicketAttachment struct {
	ID                                         uuid.UUID
	FileName, ContentType, State, RejectReason string
	SizeBytes                                  int64
}

// TicketMessage is a message in a thread.
type TicketMessage struct {
	ID                           uuid.UUID
	AuthorType, AuthorName, Body string
	CreatedAt                    time.Time
	Attachments                  []TicketAttachment
}

// TicketThread is a ticket, its messages and the caller's access requests from it.
type TicketThread struct {
	Ticket         Ticket
	Messages       []TicketMessage
	AccessRequests []Grant
}

// SupportPerson can be assigned tickets.
type SupportPerson struct {
	ID   uuid.UUID
	Name string
}

// SetTickets gives the service the storage credential for attachment
// downloads (tickets/ prefix only; nil: no downloads) and who to tell about
// replies (nil: nobody).
func (s *Service) SetTickets(files *objstore.Store, mail notify.Mailer) {
	s.files, s.mail = files, mail
}

func (s *Service) send(ctx context.Context, e notify.Email) {
	if s.mail != nil {
		_ = s.mail.Send(ctx, e) // shortcut: log-only mailer never fails; a real provider needs a retrying job
	}
}

// Tickets lists one page of the inbox, most recently updated first, with the
// support people tickets can go to and the token for the next page. status is
// empty or a ticket status; assignee is empty, "me" or "unassigned".
func (s *Service) Tickets(ctx context.Context, actor uuid.UUID, status, assignee string, p paging.Request) ([]Ticket, []SupportPerson, string, error) {
	if (status != "" && !tickets.ValidStatus(status)) || (assignee != "" && assignee != "me" && assignee != "unassigned") {
		return nil, nil, "", fmt.Errorf("%w: unknown status or assignee filter", ErrInvalidArgument)
	}
	bt, bid, err := paging.TimeArgs(p.Token)
	limit, search, err := checkPage(p, 200, err)
	if err != nil {
		return nil, nil, "", err
	}
	if err := s.requireAny(ctx, actor, ticketStaff, "ticket.list", uuid.Nil); err != nil {
		return nil, nil, "", err
	}
	var list []Ticket
	var people []SupportPerson
	var next string
	err = s.asStaff(ctx, actor, func(q *staffstore.Queries) error {
		rows, err := q.StaffListTickets(ctx, staffstore.StaffListTicketsParams{Status: status, Assignee: assignee, StaffID: actor,
			BeforeTime: bt, BeforeID: bid, Search: search, MaxRows: limit + 1})
		if err != nil {
			return fmt.Errorf("list tickets: %w", err)
		}
		rows, next = paging.Trim(rows, limit, func(r staffstore.StaffListTicketsRow) string { return paging.TimeToken(r.UpdatedAt.Time, r.ID) })
		for _, r := range rows {
			list = append(list, Ticket{ID: r.ID, OrgID: r.OrgID, OrgName: r.OrgName, Number: r.Number, Subject: r.Subject, Status: r.Status,
				CreatedByName: r.CreatedByName, AssigneeID: r.AssignedTo.UUID, AssigneeName: r.AssignedName.String, CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time})
		}
		ppl, err := q.StaffSupportPeople(ctx)
		if err != nil {
			return fmt.Errorf("support people: %w", err)
		}
		for _, p := range ppl {
			people = append(people, SupportPerson{ID: p.ID, Name: p.Name})
		}
		return nil
	})
	return list, people, next, err
}

// Ticket reads a ticket's thread; the view is audited for staff.
func (s *Service) Ticket(ctx context.Context, actor, ticketID uuid.UUID) (TicketThread, error) {
	if err := s.requireAny(ctx, actor, ticketStaff, "ticket.view", ticketID); err != nil {
		return TicketThread{}, err
	}
	var out TicketThread
	err := s.asStaff(ctx, actor, func(q *staffstore.Queries) error {
		t, err := q.StaffGetTicket(ctx, ticketID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get ticket: %w", err)
		}
		out.Ticket = Ticket{ID: t.ID, OrgID: t.OrgID, OrgName: t.OrgName, Number: t.Number, Subject: t.Subject, Status: t.Status,
			CreatedByName: t.CreatedByName, AssigneeID: t.AssignedTo.UUID, AssigneeName: t.AssignedName.String, CreatedAt: t.CreatedAt.Time, UpdatedAt: t.UpdatedAt.Time}
		msgs, err := q.StaffListTicketMessages(ctx, ticketID)
		if err != nil {
			return fmt.Errorf("list messages: %w", err)
		}
		atts, err := q.StaffListTicketAttachments(ctx, ticketID)
		if err != nil {
			return fmt.Errorf("list attachments: %w", err)
		}
		byMsg := map[uuid.UUID][]TicketAttachment{}
		for _, a := range atts {
			byMsg[a.MessageID] = append(byMsg[a.MessageID], TicketAttachment{ID: a.ID, FileName: a.FileName, ContentType: a.ContentType,
				State: a.State, RejectReason: a.RejectReason.String, SizeBytes: a.SizeBytes})
		}
		for _, m := range msgs {
			out.Messages = append(out.Messages, TicketMessage{ID: m.ID, AuthorType: m.AuthorType, AuthorName: m.AuthorName, Body: m.Body,
				CreatedAt: m.CreatedAt.Time, Attachments: byMsg[m.ID]})
		}
		grants, err := q.StaffTicketGrants(ctx, uuid.NullUUID{UUID: ticketID, Valid: true})
		if err != nil {
			return fmt.Errorf("ticket grants: %w", err)
		}
		for _, g := range grants {
			out.AccessRequests = append(out.AccessRequests, Grant{ID: g.ID, OrgID: t.OrgID, Purpose: fmt.Sprintf("Ticket #%d", t.Number),
				Status: grantStatus(g.Status, g.ExpiresAt.Time), RequestedAt: g.RequestedAt.Time, ExpiresAt: g.ExpiresAt.Time})
		}
		return auditOn(ctx, q, actor, "ticket.view", "success", "ticket", ticketID)
	})
	return out, err
}

// ReplyTicket answers the customer; the ticket then waits on them.
func (s *Service) ReplyTicket(ctx context.Context, actor, ticketID uuid.UUID, body string) (uuid.UUID, error) {
	body, err := tickets.Body(body)
	if err != nil {
		return uuid.Nil, fmt.Errorf("%w: %s", ErrInvalidArgument, err)
	}
	if err := s.requireAny(ctx, actor, ticketStaff, "ticket.reply", ticketID); err != nil {
		return uuid.Nil, err
	}
	var msg uuid.UUID
	var t staffstore.StaffGetTicketRow
	err = s.asStaff(ctx, actor, func(q *staffstore.Queries) error {
		if msg, err = q.StaffTicketReply(ctx, staffstore.StaffTicketReplyParams{TicketID: ticketID, StaffID: actor, Body: body, RequestID: requestID(ctx)}); err != nil {
			return ticketError(err, "reply")
		}
		if t, err = q.StaffGetTicket(ctx, ticketID); err != nil {
			return fmt.Errorf("get ticket: %w", err)
		}
		return auditOn(ctx, q, actor, "ticket.reply", "success", "ticket", ticketID)
	})
	if err == nil {
		s.send(ctx, notify.Email{To: notify.TicketCreator(ticketID), Subject: fmt.Sprintf("PatchPilot support replied on #%d: %s", t.Number, t.Subject),
			Body: "Open Support in the PatchPilot console to read the reply."})
	}
	return msg, err
}

// SetTicketStatus changes a ticket's status.
func (s *Service) SetTicketStatus(ctx context.Context, actor, ticketID uuid.UUID, status string) error {
	if !tickets.ValidStatus(status) {
		return fmt.Errorf("%w: unknown status", ErrInvalidArgument)
	}
	if err := s.requireAny(ctx, actor, ticketStaff, "ticket.status", ticketID); err != nil {
		return err
	}
	var t staffstore.StaffGetTicketRow
	err := s.asStaff(ctx, actor, func(q *staffstore.Queries) error {
		if _, err := q.StaffSetTicketStatus(ctx, staffstore.StaffSetTicketStatusParams{TicketID: ticketID, StaffID: actor, Status: status, RequestID: requestID(ctx)}); err != nil {
			return ticketError(err, "set status")
		}
		var err error
		if t, err = q.StaffGetTicket(ctx, ticketID); err != nil {
			return fmt.Errorf("get ticket: %w", err)
		}
		return auditOn(ctx, q, actor, "ticket.status", "success", "ticket", ticketID)
	})
	if err == nil {
		s.send(ctx, notify.Email{To: notify.TicketCreator(ticketID), Subject: fmt.Sprintf("Ticket #%d is now %s", t.Number, status),
			Body: "Open Support in the PatchPilot console to see it."})
	}
	return err
}

// AssignTicket assigns a ticket to a support staff member, or to nobody (uuid.Nil).
func (s *Service) AssignTicket(ctx context.Context, actor, ticketID, assignee uuid.UUID) error {
	if err := s.requireAny(ctx, actor, ticketStaff, "ticket.assign", ticketID); err != nil {
		return err
	}
	return s.asStaff(ctx, actor, func(q *staffstore.Queries) error {
		if _, err := q.StaffAssignTicket(ctx, staffstore.StaffAssignTicketParams{TicketID: ticketID, StaffID: actor,
			Assignee: uuid.NullUUID{UUID: assignee, Valid: assignee != uuid.Nil}}); err != nil {
			return ticketError(err, "assign")
		}
		return auditOn(ctx, q, actor, "ticket.assign", "success", "ticket", ticketID)
	})
}

// AttachmentLink presigns a short-lived download of a checked attachment;
// the download is audited for staff and in the organization.
func (s *Service) AttachmentLink(ctx context.Context, actor, ticketID, attachmentID uuid.UUID) (string, time.Time, error) {
	if err := s.requireAny(ctx, actor, ticketStaff, "ticket.attachment_download", attachmentID); err != nil {
		return "", time.Time{}, err
	}
	if s.files == nil {
		return "", time.Time{}, ErrNotConfigured
	}
	var url string
	var expires time.Time
	err := s.asStaff(ctx, actor, func(q *staffstore.Queries) error {
		org, err := q.StaffTicketAttachment(ctx, staffstore.StaffTicketAttachmentParams{TicketID: ticketID, AttachmentID: attachmentID, StaffID: actor, RequestID: requestID(ctx)})
		if err != nil {
			return ticketError(err, "attachment")
		}
		atts, err := q.StaffListTicketAttachments(ctx, ticketID)
		if err != nil {
			return fmt.Errorf("list attachments: %w", err)
		}
		for _, a := range atts {
			if a.ID == attachmentID {
				url, expires, err = s.files.PresignAttachment(ctx, tickets.VerifiedKey(org, a.ID), a.FileName, a.ContentType, tickets.LinkTTL)
				if errors.Is(err, objstore.ErrNoBucket) {
					return ErrNotConfigured
				}
				if err != nil {
					return err
				}
				return auditOn(ctx, q, actor, "ticket.attachment_download", "success", "ticket_attachment", attachmentID)
			}
		}
		return ErrNotFound
	})
	return url, expires, err
}

// RequestTicketAccess asks the ticket's organization for a support grant
// (ADR-0020) whose purpose is the ticket's number and subject, linked to the ticket.
func (s *Service) RequestTicketAccess(ctx context.Context, actor, ticketID uuid.UUID) (Grant, error) {
	if err := s.requireAny(ctx, actor, []Role{Support}, "support.request", ticketID); err != nil {
		return Grant{}, err
	}
	var g Grant
	err := s.asStaff(ctx, actor, func(q *staffstore.Queries) error {
		t, err := q.StaffGetTicket(ctx, ticketID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get ticket: %w", err)
		}
		name, err := q.SupportStaffName(ctx, actor)
		if err != nil {
			return fmt.Errorf("staff name: %w", err)
		}
		purpose := fmt.Sprintf("Ticket #%d: %s", t.Number, t.Subject) // subjects are at most 200 characters, purposes 500
		row, err := q.SupportRequestTicketGrant(ctx, staffstore.SupportRequestTicketGrantParams{OrgID: t.OrgID, StaffID: actor, StaffName: truncateName(name),
			Purpose: purpose, TicketID: uuid.NullUUID{UUID: ticketID, Valid: true}})
		if pe := new(pgconn.PgError); errors.As(err, &pe) && pe.Code == "23505" {
			return ErrAlreadyRequested
		}
		if err != nil {
			return fmt.Errorf("request grant: %w", err)
		}
		g = Grant{ID: row.ID, OrgID: t.OrgID, Purpose: purpose, Status: "requested", RequestedAt: row.RequestedAt.Time}
		return auditOn(ctx, q, actor, "support.request", "success", "organization", t.OrgID)
	})
	if err == nil {
		s.send(ctx, notify.Email{To: notify.OrgOwners(g.OrgID), Subject: "PatchPilot support asks for access: " + g.Purpose,
			Body: "An owner can allow or decline the request in Support in the PatchPilot console."})
	}
	return g, err
}

// ticketError maps the ticket functions' errors: no such ticket or ready
// attachment is NotFound, a missing support role is PermissionDenied, an
// assignee without it is InvalidArgument.
func ticketError(err error, what string) error {
	if pe := new(pgconn.PgError); errors.As(err, &pe) {
		switch pe.Code {
		case "P0002":
			return ErrNotFound
		case "42501":
			return ErrPermissionDenied
		case "22023":
			return fmt.Errorf("%w: the assignee must have the support role", ErrInvalidArgument)
		}
	}
	return fmt.Errorf("%s: %w", what, err)
}
