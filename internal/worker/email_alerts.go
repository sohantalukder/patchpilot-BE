package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/domain/webhooks"
	"github.com/sohantalukder/patchpilot/internal/platform/notify"
	"github.com/sohantalukder/patchpilot/internal/store/workerstore"
)

// AlertSender emails one alert; notify.SMTP is the real one.
type AlertSender interface {
	SendAlert(ctx context.Context, to string, a notify.Alert) error
}

// EmailAlerts is what the worker needs to email alerts (ADR-0026
// amendment). Without Mail nothing is sent and the job isn't scheduled.
type EmailAlerts struct {
	Mail AlertSender
	// ConsoleURL is the customer console's origin, for the links in each email.
	ConsoleURL string
}

// maxEmailAttempts caps the tries of one email; they follow retryDelays.
const maxEmailAttempts = 5

// EmailAlertDispatchArgs sends due alert emails.
type EmailAlertDispatchArgs struct{}

// Kind names the job.
func (EmailAlertDispatchArgs) Kind() string { return "email_alert_dispatch" }

// InsertOpts shares the webhook queue, so a slow mail server never holds the default queue.
func (EmailAlertDispatchArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: webhookQueue}
}

type emailAlertWorker struct {
	river.WorkerDefaults[EmailAlertDispatchArgs]
	pool   *pgxpool.Pool
	alerts EmailAlerts
	log    *slog.Logger
}

func (w *emailAlertWorker) Work(ctx context.Context, _ *river.Job[EmailAlertDispatchArgs]) error {
	for range 10 {
		n, err := DispatchEmailAlerts(ctx, w.pool, w.alerts, w.log)
		if err != nil || n < webhookBatch {
			return err
		}
	}
	return nil
}

// DispatchEmailAlerts claims up to 20 due alert emails, sends each once in
// parallel and records the outcome. It returns how many it claimed. pool must
// connect as pp_worker; the periodic job and the tests call it.
func DispatchEmailAlerts(ctx context.Context, pool *pgxpool.Pool, alerts EmailAlerts, log *slog.Logger) (int, error) {
	claimed, err := workerstore.New(pool).ClaimEmailAlerts(ctx, workerstore.ClaimEmailAlertsParams{
		LeaseSeconds: int32(webhookLease.Seconds()), MaxRows: webhookBatch,
	})
	if err != nil {
		return 0, fmt.Errorf("claim alert emails: %w", err)
	}
	var wg sync.WaitGroup
	for _, c := range claimed {
		wg.Go(func() {
			if err := alerts.send(ctx, pool, c); err != nil {
				log.ErrorContext(ctx, "alert email not recorded", "delivery_id", c.ID, "error", err)
			}
		})
	}
	wg.Wait()
	return len(claimed), nil
}

func (e EmailAlerts) send(ctx context.Context, pool *pgxpool.Pool, c workerstore.ClaimEmailAlertsRow) error {
	q := workerstore.New(pool)
	s, err := q.GetEmailAlertSend(ctx, c.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // the event expired, and its emails with it
	}
	if err != nil {
		return fmt.Errorf("get alert email: %w", err)
	}
	rec := workerstore.RecordEmailAlertAttemptParams{ID: c.ID, State: "succeeded", NextAttemptAt: pgtype.Timestamptz{Time: time.Now(), Valid: true}}
	switch {
	case !authz.Role(s.Role).Can(webhooks.ReadPermission(s.Type)):
		// They left the organization or their role no longer shows this event.
		rec.State = "skipped"
	case c.Attempts > maxEmailAttempts:
		rec.State, rec.Error = "failed", pgtype.Text{String: fmt.Sprintf("gave up after %d attempts", maxEmailAttempts), Valid: true}
	default:
		a, aerr := alertFor(e.ConsoleURL, c.OrgID, s.OrgName, s.Type, s.Data)
		if aerr == nil {
			aerr = e.Mail.SendAlert(ctx, s.ToEmail, a)
		}
		if aerr != nil {
			rec.Error = pgtype.Text{String: clip(aerr.Error(), 300), Valid: true}
			rec.State = "pending"
			if c.Attempts >= maxEmailAttempts {
				rec.State = "failed"
			} else {
				rec.NextAttemptAt.Time = time.Now().Add(retryDelays[c.Attempts-1])
			}
		}
	}
	if err := q.RecordEmailAlertAttempt(ctx, rec); err != nil {
		return fmt.Errorf("record alert email: %w", err)
	}
	return nil
}
