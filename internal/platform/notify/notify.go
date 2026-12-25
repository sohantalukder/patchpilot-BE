// Package notify sends people messages about their tickets (ADR-0023). There
// is no mail provider yet (it needs a founder decision): Log records each
// email it would send in the service log, which lands in ops.app_logs.
package notify

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
)

// Email is one message. To names the recipients by role and ID, never by
// address; a real provider resolves addresses when it sends. Subject and
// Body carry ticket numbers and subjects, never message text.
type Email struct {
	To      string
	Subject string
	Body    string
}

// Mailer sends email.
type Mailer interface {
	Send(ctx context.Context, e Email) error
}

// Recipients.
func TicketCreator(ticketID uuid.UUID) string { return "ticket-creator:" + ticketID.String() }
func OrgOwners(orgID uuid.UUID) string        { return "org-owners:" + orgID.String() }

// Support is the support team.
const Support = "support"

// Log is the log-only Mailer.
type Log struct{ Logger *slog.Logger }

// Send logs e and returns nil.
func (l Log) Send(ctx context.Context, e Email) error {
	l.Logger.InfoContext(ctx, "email not sent: no mail provider configured", "email_to", e.To, "email_subject", e.Subject, "email_body", e.Body)
	return nil
}

// Discard drops every email (nil Mailer in a service).
type Discard struct{}

// Send does nothing.
func (Discard) Send(context.Context, Email) error { return nil }
