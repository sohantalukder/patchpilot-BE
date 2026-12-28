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
	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/store/staffstore"
)

// ErrContactClosed means a closed contact request takes no more replies.
var ErrContactClosed = errors.New("this contact request is closed")

// ContactRequest is a confirmed message from the public contact form (ADR-0033).
type ContactRequest struct {
	ID                               uuid.UUID
	Email, Name, Topic, State        string
	CreatedAt, LastReplyAt, ClosedAt time.Time // zero when not yet
	Read                             bool
}

// ContactReply is a staff reply; SentAt is zero until the email went out.
type ContactReply struct {
	ID                uuid.UUID
	StaffName, Body   string
	CreatedAt, SentAt time.Time
}

// ContactThread is a request with its message and replies.
type ContactThread struct {
	Request ContactRequest
	Message string
	Replies []ContactReply
}

func validContactState(s string) bool { return s == "open" || s == "answered" || s == "closed" }

// ContactRequests lists one page of confirmed requests, newest first, and
// the token for the next page. state is empty, open, answered or closed.
func (s *Service) ContactRequests(ctx context.Context, actor uuid.UUID, state string, p paging.Request) ([]ContactRequest, string, error) {
	if state != "" && !validContactState(state) {
		return nil, "", fmt.Errorf("%w: state must be open, answered or closed", ErrInvalidArgument)
	}
	bt, bid, err := paging.TimeArgs(p.Token)
	limit, search, err := checkPage(p, 200, err)
	if err != nil {
		return nil, "", err
	}
	if err := s.requireAny(ctx, actor, ticketStaff, "contact.list", uuid.Nil); err != nil {
		return nil, "", err
	}
	var list []ContactRequest
	var next string
	err = s.asStaff(ctx, actor, func(q *staffstore.Queries) error {
		rows, err := q.StaffListContactRequests(ctx, staffstore.StaffListContactRequestsParams{State: state, BeforeTime: bt, BeforeID: bid, Search: search, MaxRows: limit + 1})
		if err != nil {
			return fmt.Errorf("list contact requests: %w", err)
		}
		rows, next = paging.Trim(rows, limit, func(r staffstore.StaffListContactRequestsRow) string { return paging.TimeToken(r.CreatedAt.Time, r.ID) })
		for _, r := range rows {
			list = append(list, ContactRequest{ID: r.ID, Email: r.Email, Name: r.Name, Topic: r.Topic, State: r.State, CreatedAt: r.CreatedAt.Time,
				LastReplyAt: r.LastReplyAt.Time, ClosedAt: r.ClosedAt.Time, Read: r.ReadAt.Valid})
		}
		return nil
	})
	return list, next, err
}

// ContactRequest reads a request with its replies and marks it read; the view is audited.
func (s *Service) ContactRequest(ctx context.Context, actor, id uuid.UUID) (ContactThread, error) {
	if err := s.requireAny(ctx, actor, ticketStaff, "contact.view", id); err != nil {
		return ContactThread{}, err
	}
	var out ContactThread
	err := s.asStaff(ctx, actor, func(q *staffstore.Queries) error {
		if err := q.StaffReadContactRequest(ctx, staffstore.StaffReadContactRequestParams{RequestID: id, StaffID: actor, AuditRequestID: requestID(ctx)}); err != nil {
			return contactError(err, "read")
		}
		r, err := q.StaffGetContactRequest(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get contact request: %w", err)
		}
		out.Request = ContactRequest{ID: r.ID, Email: r.Email, Name: r.Name, Topic: r.Topic, State: r.State, CreatedAt: r.CreatedAt.Time,
			LastReplyAt: r.LastReplyAt.Time, ClosedAt: r.ClosedAt.Time, Read: r.ReadAt.Valid}
		out.Message = r.Message
		replies, err := q.StaffListContactReplies(ctx, id)
		if err != nil {
			return fmt.Errorf("list contact replies: %w", err)
		}
		for _, p := range replies {
			out.Replies = append(out.Replies, ContactReply{ID: p.ID, StaffName: p.StaffName, Body: p.Body, CreatedAt: p.CreatedAt.Time, SentAt: p.SentAt.Time})
		}
		return nil
	})
	return out, err
}

// ReplyContactRequest stores a reply and queues its email; the request is then answered.
func (s *Service) ReplyContactRequest(ctx context.Context, actor, id uuid.UUID, body string) (uuid.UUID, error) {
	body, err := tickets.Body(body)
	if err != nil {
		return uuid.Nil, fmt.Errorf("%w: %s", ErrInvalidArgument, err)
	}
	if err := s.requireAny(ctx, actor, ticketStaff, "contact.reply", id); err != nil {
		return uuid.Nil, err
	}
	var reply uuid.UUID
	err = s.asStaff(ctx, actor, func(q *staffstore.Queries) error {
		reply, err = q.StaffReplyContactRequest(ctx, staffstore.StaffReplyContactRequestParams{RequestID: id, StaffID: actor, Body: body, AuditRequestID: requestID(ctx)})
		return contactError(err, "reply")
	})
	return reply, err
}

// CloseContactRequest closes a request; closing a closed one changes nothing.
func (s *Service) CloseContactRequest(ctx context.Context, actor, id uuid.UUID) error {
	if err := s.requireAny(ctx, actor, ticketStaff, "contact.close", id); err != nil {
		return err
	}
	return s.asStaff(ctx, actor, func(q *staffstore.Queries) error {
		return contactError(q.StaffCloseContactRequest(ctx, staffstore.StaffCloseContactRequestParams{RequestID: id, StaffID: actor, AuditRequestID: requestID(ctx)}), "close")
	})
}

func contactError(err error, what string) error {
	if pe := new(pgconn.PgError); errors.As(err, &pe) && pe.Code == "55000" {
		return ErrContactClosed
	}
	if err == nil {
		return nil
	}
	return ticketError(err, "contact "+what)
}
