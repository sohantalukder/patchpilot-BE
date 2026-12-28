package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/textproto"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/sohantalukder/patchpilot/internal/domain/contact"
	"github.com/sohantalukder/patchpilot/internal/store/workerstore"
)

// ContactSender emails contact-form mail; notify.SMTP is the real one.
type ContactSender interface {
	SendContactConfirm(ctx context.Context, to, name, link string, ttl time.Duration) error
	SendContactReply(ctx context.Context, to, replyTo, name, reply string) error
}

// ContactMail is what the worker needs for contact-form emails (ADR-0033).
// Without Mail or ConfirmURL neither email job is registered.
type ContactMail struct {
	Mail ContactSender
	// ConfirmURL is customer-api's public /v1/contact/confirm.
	ConfirmURL string
	// ReplyTo receives answers to staff replies; empty means MAIL_FROM.
	ReplyTo string
}

func (c ContactMail) enabled() bool { return c.Mail != nil && c.ConfirmURL != "" }

type contactConfirmWorker struct {
	river.WorkerDefaults[contact.ConfirmEmailArgs]
	pool *pgxpool.Pool
	mail ContactMail
}

func (w *contactConfirmWorker) Work(ctx context.Context, job *river.Job[contact.ConfirmEmailArgs]) error {
	return SendContactConfirm(ctx, w.pool, w.mail, job.Args.RequestID)
}

// SendContactConfirm gives a pending request a new link and emails it; any
// earlier link stops working. A request that is gone or confirmed is skipped.
// pool must connect as pp_worker; the job and the tests call it.
func SendContactConfirm(ctx context.Context, pool *pgxpool.Pool, c ContactMail, requestID uuid.UUID) error {
	raw, hash := contact.NewToken()
	r, err := workerstore.New(pool).SetContactConfirmToken(ctx, workerstore.SetContactConfirmTokenParams{
		ID: requestID, TokenHash: hash, TtlSeconds: int32(contact.ConfirmTTL.Seconds()),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("set contact token: %w", err)
	}
	if err := c.Mail.SendContactConfirm(ctx, r.Email, r.Name, c.ConfirmURL+"?token="+raw, contact.ConfirmTTL); err != nil {
		return mailFailure("contact confirmation", err)
	}
	return nil
}

type contactReplyWorker struct {
	river.WorkerDefaults[contact.ReplyEmailArgs]
	pool *pgxpool.Pool
	mail ContactMail
}

func (w *contactReplyWorker) Work(ctx context.Context, job *river.Job[contact.ReplyEmailArgs]) error {
	return SendContactReply(ctx, w.pool, w.mail, job.Args.ReplyID)
}

// SendContactReply emails a staff reply once and records when it went out.
// pool must connect as pp_worker; the job and the tests call it.
func SendContactReply(ctx context.Context, pool *pgxpool.Pool, c ContactMail, replyID uuid.UUID) error {
	q := workerstore.New(pool)
	r, err := q.GetContactReplyForSend(ctx, replyID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && r.SentAt.Valid) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get contact reply: %w", err)
	}
	if err := c.Mail.SendContactReply(ctx, r.Email, c.ReplyTo, r.Name, r.Body); err != nil {
		return mailFailure("contact reply", err)
	}
	if err := q.MarkContactReplySent(ctx, replyID); err != nil {
		return fmt.Errorf("mark contact reply sent: %w", err)
	}
	return nil
}

// mailFailure keeps a mail server's reply code but not its text, which can
// quote the recipient's address, out of River's error log.
func mailFailure(what string, err error) error {
	if te := new(textproto.Error); errors.As(err, &te) {
		return fmt.Errorf("%s: mail server answered %d", what, te.Code)
	}
	return fmt.Errorf("%s: %w", what, err)
}

// ContactRetentionArgs deletes unconfirmed contact requests after 72 hours
// and closed ones 12 months after closing, and clears client address hashes
// after 30 days (ADR-0033 §9).
type ContactRetentionArgs struct{}

// Kind names the job.
func (ContactRetentionArgs) Kind() string { return "contact_retention" }

type contactRetentionWorker struct {
	river.WorkerDefaults[ContactRetentionArgs]
	pool *pgxpool.Pool
	log  *slog.Logger
}

func (w *contactRetentionWorker) Work(ctx context.Context, _ *river.Job[ContactRetentionArgs]) error {
	deleted, cleared, err := ContactRetention(ctx, w.pool)
	if err == nil {
		w.log.InfoContext(ctx, "contact retention", "deleted", deleted, "addresses_cleared", cleared)
	}
	return err
}

// ContactRetention runs the contact retention rules once. pool must connect as pp_worker.
func ContactRetention(ctx context.Context, pool *pgxpool.Pool) (deleted, cleared int64, err error) {
	q := workerstore.New(pool)
	if deleted, err = q.DeleteExpiredContactRequests(ctx); err != nil {
		return 0, 0, fmt.Errorf("delete contact requests: %w", err)
	}
	if cleared, err = q.ClearOldContactIPHashes(ctx); err != nil {
		return deleted, 0, fmt.Errorf("clear contact address hashes: %w", err)
	}
	return deleted, cleared, nil
}
