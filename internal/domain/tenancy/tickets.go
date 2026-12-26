package tenancy

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/domain/tickets"
	"github.com/sohantalukder/patchpilot/internal/platform/notify"
	"github.com/sohantalukder/patchpilot/internal/platform/objstore"
	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// ErrNotConfigured means attachment downloads have no storage configured.
var ErrNotConfigured = errors.New("attachment downloads are not configured")

// TicketSummary is a ticket in the organization's list (ADR-0023).
type TicketSummary struct {
	Number                         int32
	Subject, Status, CreatedByName string
	CreatedAt, UpdatedAt           time.Time
	Unread                         int32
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
	Mine                         bool
	Attachments                  []TicketAttachment
}

// Ticket is a ticket, its thread and the support access asked for from it.
type Ticket struct {
	Summary        TicketSummary
	Messages       []TicketMessage
	AccessRequests []SupportGrant
}

// AttachmentUpload is a declared attachment and where to send its bytes.
type AttachmentUpload struct {
	Attachment TicketAttachment
	Upload     objstore.Upload
}

// SetMailer sets who is told about ticket activity; nil tells nobody.
func (s *Service) SetMailer(m notify.Mailer) { s.mail = m }

func (s *Service) send(ctx context.Context, e notify.Email) {
	if s.mail != nil {
		_ = s.mail.Send(ctx, e) // shortcut: log-only mailer never fails; a real provider needs a retrying job
	}
}

// Tickets lists the tickets the caller can see: their own, or all of the
// organization's for owners and admins; one page, most recently updated first,
// and the token for the next page.
func (s *Service) Tickets(ctx context.Context, identityID, orgID uuid.UUID, p paging.Request) ([]TicketSummary, string, error) {
	bt, bid, err := paging.TimeArgs(p.Token)
	limit, search, err := checkPage(p, 200, err)
	if err != nil {
		return nil, "", err
	}
	var out []TicketSummary
	var next string
	err = s.withMember(ctx, identityID, orgID, authz.OrgRead, "ticket.list", func(q *tenantstore.Queries, m member) error {
		rows, err := q.ListTickets(ctx, tenantstore.ListTicketsParams{OrgID: orgID, IdentityID: identityID, SeeAll: m.role.Can(authz.SupportGrants), BeforeTime: bt, BeforeID: bid, Search: search, MaxRows: limit + 1})
		if err != nil {
			return fmt.Errorf("list tickets: %w", err)
		}
		rows, next = paging.Trim(rows, limit, func(r tenantstore.ListTicketsRow) string { return paging.TimeToken(r.UpdatedAt.Time, r.ID) })
		for _, r := range rows {
			out = append(out, TicketSummary{Number: r.Number, Subject: r.Subject, Status: r.Status, CreatedByName: r.CreatedByName,
				CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time, Unread: r.Unread})
		}
		return nil
	})
	return out, next, err
}

// GetTicket returns a ticket's thread and marks it read for the caller.
func (s *Service) GetTicket(ctx context.Context, identityID, orgID uuid.UUID, number int32) (Ticket, error) {
	var out Ticket
	err := s.withMember(ctx, identityID, orgID, authz.OrgRead, "ticket.get", func(q *tenantstore.Queries, m member) error {
		t, err := visibleTicket(ctx, q, m, number)
		if err != nil {
			return err
		}
		out.Summary = TicketSummary{Number: t.Number, Subject: t.Subject, Status: t.Status, CreatedByName: t.CreatedByName, CreatedAt: t.CreatedAt.Time, UpdatedAt: t.UpdatedAt.Time}
		msgs, err := q.ListTicketMessages(ctx, tenantstore.ListTicketMessagesParams{OrgID: orgID, TicketID: t.ID})
		if err != nil {
			return fmt.Errorf("list messages: %w", err)
		}
		atts, err := q.ListTicketAttachments(ctx, tenantstore.ListTicketAttachmentsParams{OrgID: orgID, TicketID: t.ID})
		if err != nil {
			return fmt.Errorf("list attachments: %w", err)
		}
		byMsg := map[uuid.UUID][]TicketAttachment{}
		for _, a := range atts {
			byMsg[a.MessageID] = append(byMsg[a.MessageID], TicketAttachment{ID: a.ID, FileName: a.FileName, ContentType: a.ContentType,
				State: a.State, RejectReason: a.RejectReason.String, SizeBytes: a.SizeBytes})
		}
		for _, x := range msgs {
			out.Messages = append(out.Messages, TicketMessage{ID: x.ID, AuthorType: x.AuthorType, AuthorName: x.AuthorName, Body: x.Body,
				CreatedAt: x.CreatedAt.Time, Mine: x.AuthorType == "customer" && x.AuthorID == identityID, Attachments: byMsg[x.ID]})
		}
		grants, err := q.ListTicketGrants(ctx, tenantstore.ListTicketGrantsParams{OrgID: orgID, TicketID: uuid.NullUUID{UUID: t.ID, Valid: true}})
		if err != nil {
			return fmt.Errorf("list ticket grants: %w", err)
		}
		for _, g := range grants {
			out.AccessRequests = append(out.AccessRequests, SupportGrant{ID: g.ID, StaffName: g.StaffName, Purpose: g.Purpose,
				Status: grantStatus(g.Status, g.ExpiresAt.Time), RequestedAt: g.RequestedAt.Time, ExpiresAt: g.ExpiresAt.Time})
		}
		return q.MarkTicketRead(ctx, tenantstore.MarkTicketReadParams{OrgID: orgID, TicketID: t.ID, IdentityID: identityID})
	})
	return out, err
}

// CreateTicket opens a ticket with its first message; any member may.
func (s *Service) CreateTicket(ctx context.Context, identityID, orgID uuid.UUID, subject, body string) (int32, uuid.UUID, error) {
	subject, err := tickets.Subject(subject)
	if err != nil {
		return 0, uuid.Nil, fmt.Errorf("%w: %s", ErrInvalidArgument, err)
	}
	if body, err = tickets.Body(body); err != nil {
		return 0, uuid.Nil, fmt.Errorf("%w: %s", ErrInvalidArgument, err)
	}
	var number int32
	var msgID uuid.UUID
	err = s.withMember(ctx, identityID, orgID, authz.OrgRead, "ticket.create", func(q *tenantstore.Queries, m member) error {
		if err := q.LockOrgTickets(ctx, orgID.String()); err != nil {
			return fmt.Errorf("lock tickets: %w", err)
		}
		name, err := q.TicketIdentityName(ctx, identityID)
		if err != nil {
			return fmt.Errorf("identity name: %w", err)
		}
		t, err := q.InsertTicket(ctx, tenantstore.InsertTicketParams{OrgID: orgID, Subject: subject, CreatedBy: identityID, CreatedByName: name})
		if err != nil {
			return fmt.Errorf("insert ticket: %w", err)
		}
		msg, err := q.InsertTicketMessage(ctx, tenantstore.InsertTicketMessageParams{OrgID: orgID, TicketID: t.ID, AuthorID: identityID, AuthorName: name, Body: body})
		if err != nil {
			return fmt.Errorf("insert message: %w", err)
		}
		number, msgID = t.Number, msg.ID
		return audit(ctx, q, m, "ticket.create", "success", "ticket", t.ID)
	})
	if err == nil {
		s.send(ctx, notify.Email{To: notify.Support, Subject: fmt.Sprintf("New ticket #%d: %s", number, subject), Body: "A customer opened a ticket. Open the staff console to answer."})
	}
	return number, msgID, err
}

// ReplyTicket adds the caller's message; it waits on support again, even if it was resolved.
func (s *Service) ReplyTicket(ctx context.Context, identityID, orgID uuid.UUID, number int32, body string) (uuid.UUID, error) {
	body, err := tickets.Body(body)
	if err != nil {
		return uuid.Nil, fmt.Errorf("%w: %s", ErrInvalidArgument, err)
	}
	var msgID uuid.UUID
	var subject string
	err = s.withMember(ctx, identityID, orgID, authz.OrgRead, "ticket.reply", func(q *tenantstore.Queries, m member) error {
		t, err := visibleTicket(ctx, q, m, number)
		if err != nil {
			return err
		}
		name, err := q.TicketIdentityName(ctx, identityID)
		if err != nil {
			return fmt.Errorf("identity name: %w", err)
		}
		msg, err := q.InsertTicketMessage(ctx, tenantstore.InsertTicketMessageParams{OrgID: orgID, TicketID: t.ID, AuthorID: identityID, AuthorName: name, Body: body})
		if err != nil {
			return fmt.Errorf("insert message: %w", err)
		}
		if err := q.SetTicketStatus(ctx, tenantstore.SetTicketStatusParams{OrgID: orgID, ID: t.ID, Status: tickets.WaitingOnSupport}); err != nil {
			return fmt.Errorf("set status: %w", err)
		}
		msgID, subject = msg.ID, t.Subject
		return audit(ctx, q, m, "ticket.reply", "success", "ticket", t.ID)
	})
	if err == nil {
		s.send(ctx, notify.Email{To: notify.Support, Subject: fmt.Sprintf("Customer replied on #%d: %s", number, subject), Body: "Open the staff console to read it."})
	}
	return msgID, err
}

// ResolveTicket marks a ticket the caller can see resolved.
func (s *Service) ResolveTicket(ctx context.Context, identityID, orgID uuid.UUID, number int32) error {
	return s.withMember(ctx, identityID, orgID, authz.OrgRead, "ticket.resolve", func(q *tenantstore.Queries, m member) error {
		t, err := visibleTicket(ctx, q, m, number)
		if err != nil {
			return err
		}
		if err := q.SetTicketStatus(ctx, tenantstore.SetTicketStatusParams{OrgID: orgID, ID: t.ID, Status: tickets.Resolved}); err != nil {
			return fmt.Errorf("set status: %w", err)
		}
		return audit(ctx, q, m, "ticket.resolve", "success", "ticket", t.ID)
	})
}

// CreateAttachmentUpload declares a file on one of the caller's own messages
// and presigns its upload. The worker checks it once completed, or once the
// upload URL has expired.
func (s *Service) CreateAttachmentUpload(ctx context.Context, identityID, orgID uuid.UUID, number int32, messageID uuid.UUID,
	fileName, contentType, sha256 string, size int64) (AttachmentUpload, error) {
	if err := tickets.Attachment(fileName, contentType, sha256, size); err != nil {
		return AttachmentUpload{}, fmt.Errorf("%w: %s", ErrInvalidArgument, err)
	}
	var out AttachmentUpload
	err := s.withMember(ctx, identityID, orgID, authz.OrgRead, "ticket.attachment", func(q *tenantstore.Queries, m member) error {
		if err := q.LockOrgTickets(ctx, orgID.String()); err != nil {
			return fmt.Errorf("lock tickets: %w", err)
		}
		t, err := visibleTicket(ctx, q, m, number)
		if err != nil {
			return err
		}
		author, err := q.GetTicketMessageAuthor(ctx, tenantstore.GetTicketMessageAuthorParams{OrgID: orgID, TicketID: t.ID, ID: messageID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (author.AuthorType != "customer" || author.AuthorID != identityID)) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get message: %w", err)
		}
		n, err := q.CountMessageAttachments(ctx, tenantstore.CountMessageAttachmentsParams{OrgID: orgID, MessageID: messageID})
		if err != nil {
			return fmt.Errorf("count attachments: %w", err)
		}
		if n >= tickets.MaxAttachmentsPerReply {
			return fmt.Errorf("%w: a message can have at most %d files", ErrQuotaExceeded, tickets.MaxAttachmentsPerReply)
		}
		expires := time.Now().Add(tickets.UploadTTL)
		row, err := q.InsertTicketAttachment(ctx, tenantstore.InsertTicketAttachmentParams{OrgID: orgID, TicketID: t.ID, MessageID: messageID,
			FileName: fileName, SizeBytes: size, ContentType: contentType, Sha256: sha256, UploadExpiresAt: timestamptz(expires)})
		if err != nil {
			return fmt.Errorf("insert attachment: %w", err)
		}
		up, err := s.staging.PresignUpload(ctx, tickets.StagingKey(orgID, row.ID), size, tickets.UploadTTL)
		if err != nil {
			return err
		}
		args := tickets.CheckArgs{OrgID: orgID, AttachmentID: row.ID}
		if err := s.insertJob(ctx, q, args, &river.InsertOpts{ScheduledAt: expires.Add(tickets.CheckDelay)}); err != nil {
			return err
		}
		out = AttachmentUpload{Attachment: TicketAttachment{ID: row.ID, FileName: fileName, ContentType: contentType, State: row.State, SizeBytes: size}, Upload: up}
		return audit(ctx, q, m, "ticket.attachment", "success", "ticket_attachment", row.ID)
	})
	return out, err
}

// CompleteAttachment asks the worker to check an uploaded file now. Calling
// it again, or after the check, changes nothing.
func (s *Service) CompleteAttachment(ctx context.Context, identityID, orgID uuid.UUID, number int32, attachmentID uuid.UUID) (TicketAttachment, error) {
	var out TicketAttachment
	err := s.withMember(ctx, identityID, orgID, authz.OrgRead, "ticket.attachment_complete", func(q *tenantstore.Queries, m member) error {
		a, err := visibleAttachment(ctx, q, m, number, attachmentID)
		if err != nil {
			return err
		}
		out = a
		if a.State != "pending" {
			return nil
		}
		return s.insertJob(ctx, q, tickets.CheckArgs{OrgID: orgID, AttachmentID: attachmentID}, nil)
	})
	return out, err
}

// AttachmentLink presigns a short-lived download of a checked file for a
// member who can see the ticket, and records it in the audit log.
func (s *Service) AttachmentLink(ctx context.Context, identityID, orgID uuid.UUID, number int32, attachmentID uuid.UUID) (string, time.Time, error) {
	var url string
	var expires time.Time
	err := s.withMember(ctx, identityID, orgID, authz.OrgRead, "ticket.attachment_download", func(q *tenantstore.Queries, m member) error {
		a, err := visibleAttachment(ctx, q, m, number, attachmentID)
		if err != nil {
			return err
		}
		if a.State != "ready" {
			return ErrNotFound
		}
		url, expires, err = s.staging.PresignAttachment(ctx, tickets.VerifiedKey(orgID, attachmentID), a.FileName, a.ContentType, tickets.LinkTTL)
		if errors.Is(err, objstore.ErrNoBucket) {
			return ErrNotConfigured
		}
		if err != nil {
			return err
		}
		return audit(ctx, q, m, "ticket.attachment_download", "success", "ticket_attachment", attachmentID)
	})
	return url, expires, err
}

// visibleTicket loads a ticket by number if the caller opened it or may see
// all of the organization's tickets; otherwise it is NotFound.
func visibleTicket(ctx context.Context, q *tenantstore.Queries, m member, number int32) (tenantstore.GetTicketByNumberRow, error) {
	t, err := q.GetTicketByNumber(ctx, tenantstore.GetTicketByNumberParams{OrgID: m.orgID, Number: number})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && t.CreatedBy != m.identityID && !m.role.Can(authz.SupportGrants)) {
		return t, ErrNotFound
	}
	if err != nil {
		return t, fmt.Errorf("get ticket: %w", err)
	}
	return t, nil
}

func visibleAttachment(ctx context.Context, q *tenantstore.Queries, m member, number int32, attachmentID uuid.UUID) (TicketAttachment, error) {
	t, err := visibleTicket(ctx, q, m, number)
	if err != nil {
		return TicketAttachment{}, err
	}
	a, err := q.GetTicketAttachment(ctx, tenantstore.GetTicketAttachmentParams{OrgID: m.orgID, TicketID: t.ID, ID: attachmentID})
	if errors.Is(err, pgx.ErrNoRows) {
		return TicketAttachment{}, ErrNotFound
	}
	if err != nil {
		return TicketAttachment{}, fmt.Errorf("get attachment: %w", err)
	}
	return TicketAttachment{ID: a.ID, FileName: a.FileName, ContentType: a.ContentType, State: a.State, RejectReason: a.RejectReason.String,
		SizeBytes: a.SizeBytes}, nil
}

// grantStatus reports an active grant past its expiry as expired.
func grantStatus(status string, expiresAt time.Time) string {
	if status == "active" && !expiresAt.After(time.Now()) {
		return "expired"
	}
	return status
}
