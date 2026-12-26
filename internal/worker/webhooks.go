package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/sohantalukder/patchpilot/internal/domain/webhooks"
	"github.com/sohantalukder/patchpilot/internal/platform/sealing"
	"github.com/sohantalukder/patchpilot/internal/store/workerstore"
)

// Webhooks is what the worker needs to deliver alert webhooks (ADR-0026).
// Without Secrets nothing is delivered and the webhook jobs aren't scheduled.
type Webhooks struct {
	Secrets *sealing.Sealer
	Guard   webhooks.Guard
	Client  *http.Client
}

// MaxWebhookAttempts caps the tries of one delivery; retryDelays spaces them
// over about 22.5 hours.
const MaxWebhookAttempts = 8

var retryDelays = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, time.Hour, 3 * time.Hour, 6 * time.Hour, 12 * time.Hour}

const (
	webhookBatch = 20
	// webhookLease outlasts an attempt (webhooks.Timeout) by far; a send that
	// died with its worker is claimed again once it passes.
	webhookLease = 2 * time.Minute
	webhookQueue = "webhooks"
)

// WebhookDispatchArgs sends due webhook deliveries.
type WebhookDispatchArgs struct{}

// Kind names the job.
func (WebhookDispatchArgs) Kind() string { return "webhook_dispatch" }

// InsertOpts keeps slow customer endpoints from holding the default queue's workers.
func (WebhookDispatchArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: webhookQueue}
}

// WebhookRetentionArgs deletes webhook events and deliveries after 45 days.
type WebhookRetentionArgs struct{}

// Kind names the job.
func (WebhookRetentionArgs) Kind() string { return "webhook_retention" }

type webhookDispatchWorker struct {
	river.WorkerDefaults[WebhookDispatchArgs]
	pool  *pgxpool.Pool
	hooks Webhooks
	log   *slog.Logger
}

func (w *webhookDispatchWorker) Work(ctx context.Context, _ *river.Job[WebhookDispatchArgs]) error {
	for range 10 {
		n, err := DispatchWebhooks(ctx, w.pool, w.hooks, w.log)
		if err != nil || n < webhookBatch {
			return err
		}
	}
	return nil
}

type webhookRetentionWorker struct {
	river.WorkerDefaults[WebhookRetentionArgs]
	pool *pgxpool.Pool
}

func (w *webhookRetentionWorker) Work(ctx context.Context, _ *river.Job[WebhookRetentionArgs]) error {
	for {
		n, err := workerstore.New(w.pool).DeleteOldWebhookEvents(ctx)
		if err != nil || n == 0 {
			return err
		}
	}
}

// DispatchWebhooks claims up to 20 due deliveries, makes one attempt at each
// in parallel and records the outcome. It returns how many it claimed. pool
// must connect as pp_worker; the periodic job and the tests call it.
func DispatchWebhooks(ctx context.Context, pool *pgxpool.Pool, hooks Webhooks, log *slog.Logger) (int, error) {
	claimed, err := workerstore.New(pool).ClaimWebhookDeliveries(ctx, workerstore.ClaimWebhookDeliveriesParams{
		LeaseSeconds: int32(webhookLease.Seconds()), MaxRows: webhookBatch,
	})
	if err != nil {
		return 0, fmt.Errorf("claim webhook deliveries: %w", err)
	}
	var wg sync.WaitGroup
	for _, c := range claimed {
		wg.Go(func() {
			if err := hooks.deliver(ctx, pool, c); err != nil {
				log.ErrorContext(ctx, "webhook delivery not recorded", "delivery_id", c.ID, "error", err)
			}
		})
	}
	wg.Wait()
	return len(claimed), nil
}

// envelope is the body every endpoint receives. The event ID stays the same
// across retries and redeliveries, so receivers deduplicate on it.
type envelope struct {
	ID             uuid.UUID       `json:"id"`
	Type           string          `json:"type"`
	CreatedAt      time.Time       `json:"createdAt"`
	OrganizationID uuid.UUID       `json:"organizationId"`
	Data           json.RawMessage `json:"data"`
}

// attempt is one try's outcome as the delivery log keeps it.
type attempt struct {
	status   int
	duration time.Duration
	err      string
	snippet  string
	final    bool // no retry would help
}

func (h Webhooks) deliver(ctx context.Context, pool *pgxpool.Pool, c workerstore.ClaimWebhookDeliveriesRow) error {
	q := workerstore.New(pool)
	s, err := q.GetWebhookSend(ctx, c.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // the endpoint was deleted, and its deliveries with it
	}
	if err != nil {
		return fmt.Errorf("get webhook send: %w", err)
	}
	var a attempt
	if c.Attempts > MaxWebhookAttempts {
		a = attempt{err: fmt.Sprintf("gave up after %d attempts", MaxWebhookAttempts), final: true}
	} else {
		a = h.try(ctx, c, s)
	}
	rec := workerstore.RecordWebhookAttemptParams{ID: c.ID, State: "pending", DurationMs: pgtype.Int4{Int32: int32(a.duration.Milliseconds()), Valid: true}}
	switch {
	case a.status >= 200 && a.status < 300:
		rec.State = "succeeded"
	case a.final || c.Attempts >= MaxWebhookAttempts:
		rec.State = "failed"
	default:
		rec.NextAttemptAt = pgtype.Timestamptz{Time: time.Now().Add(retryDelays[min(int(c.Attempts), len(retryDelays))-1]), Valid: true}
	}
	if !rec.NextAttemptAt.Valid {
		rec.NextAttemptAt = pgtype.Timestamptz{Time: time.Now(), Valid: true}
	}
	if a.status != 0 {
		rec.StatusCode = pgtype.Int4{Int32: int32(a.status), Valid: true}
	}
	if a.err != "" {
		rec.Error = pgtype.Text{String: clip(a.err, 300), Valid: true}
	}
	if a.snippet != "" {
		rec.ResponseSnippet = pgtype.Text{String: a.snippet, Valid: true}
	}
	if err := q.RecordWebhookAttempt(ctx, rec); err != nil {
		return fmt.Errorf("record webhook attempt: %w", err)
	}
	return nil
}

// try sends the event once. The URL is checked again because the guard's
// rules may have changed since the endpoint was created.
func (h Webhooks) try(ctx context.Context, c workerstore.ClaimWebhookDeliveriesRow, s workerstore.GetWebhookSendRow) attempt {
	u, err := h.Guard.CheckURL(s.Url)
	if err != nil {
		return attempt{err: err.Error(), final: true}
	}
	sealed, err := h.Secrets.Open(s.SecretSealed, s.EndpointID)
	if err != nil {
		return attempt{err: "the signing secret could not be read; rotate it"}
	}
	body, err := json.Marshal(envelope{ID: s.EventID, Type: s.Type, CreatedAt: s.CreatedAt.Time.UTC(), OrganizationID: c.OrgID, Data: s.Data})
	if err != nil {
		return attempt{err: "the event could not be encoded", final: true}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return attempt{err: err.Error(), final: true}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "PatchPilot-Webhooks/1")
	req.Header.Set("PatchPilot-Event-Id", s.EventID.String())
	req.Header.Set("PatchPilot-Event-Type", s.Type)
	req.Header.Set("PatchPilot-Delivery-Attempt", fmt.Sprint(c.Attempts))
	req.Header.Set(webhooks.SignatureHeader, webhooks.Sign(string(sealed), time.Now(), body))
	start := time.Now()
	res, err := h.Client.Do(req)
	if err != nil {
		return attempt{duration: time.Since(start), err: err.Error()}
	}
	defer res.Body.Close()
	// Only a short snippet is read and kept; the rest of the body is never read.
	b, _ := io.ReadAll(io.LimitReader(res.Body, 256))
	a := attempt{status: res.StatusCode, duration: time.Since(start), snippet: printable(string(b))}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		a.err = "the endpoint answered " + res.Status
	}
	return a
}

// printable keeps valid UTF-8 without control characters (Postgres text refuses NUL).
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
