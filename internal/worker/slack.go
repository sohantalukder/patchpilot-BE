package worker

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/sohantalukder/patchpilot/internal/store/workerstore"
)

// SlackDispatchArgs posts due monitor alerts to Slack channels (ADR-0048).
type SlackDispatchArgs struct{}

// Kind names the job.
func (SlackDispatchArgs) Kind() string { return "slack_dispatch" }

// InsertOpts shares the webhook queue, so a slow Slack never holds the default queue.
func (SlackDispatchArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{Queue: webhookQueue} }

type slackDispatchWorker struct {
	river.WorkerDefaults[SlackDispatchArgs]
	pool   *pgxpool.Pool
	hooks  Webhooks
	alerts EmailAlerts
	log    *slog.Logger
}

func (w *slackDispatchWorker) Work(ctx context.Context, _ *river.Job[SlackDispatchArgs]) error {
	for range 10 {
		n, err := DispatchSlack(ctx, w.pool, w.hooks, w.alerts.ConsoleURL, w.log)
		if err != nil || n < webhookBatch {
			return err
		}
	}
	return nil
}

// DispatchSlack claims up to 20 due Slack posts, makes one attempt at each in
// parallel and records the outcome; tries follow the email schedule. It
// returns how many it claimed. pool connects as pp_worker; consoleURL is for
// the links. The periodic job and the tests call it.
func DispatchSlack(ctx context.Context, pool *pgxpool.Pool, hooks Webhooks, consoleURL string, log *slog.Logger) (int, error) {
	claimed, err := workerstore.New(pool).ClaimSlackDeliveries(ctx, workerstore.ClaimSlackDeliveriesParams{
		LeaseSeconds: int32(webhookLease.Seconds()), MaxRows: webhookBatch,
	})
	if err != nil {
		return 0, fmt.Errorf("claim slack deliveries: %w", err)
	}
	var wg sync.WaitGroup
	for _, c := range claimed {
		wg.Go(func() {
			if err := hooks.postSlack(ctx, pool, consoleURL, c); err != nil {
				log.ErrorContext(ctx, "slack delivery not recorded", "delivery_id", c.ID, "error", err)
			}
		})
	}
	wg.Wait()
	return len(claimed), nil
}

func (h Webhooks) postSlack(ctx context.Context, pool *pgxpool.Pool, consoleURL string, c workerstore.ClaimSlackDeliveriesRow) error {
	q := workerstore.New(pool)
	s, err := q.GetSlackSend(ctx, c.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // the channel was deleted, or the event expired, and the delivery with it
	}
	if err != nil {
		return fmt.Errorf("get slack send: %w", err)
	}
	rec := workerstore.RecordSlackAttemptParams{ID: c.ID, State: "succeeded", NextAttemptAt: pgtype.Timestamptz{Time: time.Now(), Valid: true}}
	final := false
	if c.Attempts > maxEmailAttempts {
		err, final = fmt.Errorf("gave up after %d attempts", maxEmailAttempts), true
	} else {
		final, err = h.trySlack(ctx, consoleURL, c, s)
	}
	if err != nil {
		rec.Error = pgtype.Text{String: clip(err.Error(), 300), Valid: true}
		switch {
		case final || c.Attempts >= maxEmailAttempts:
			rec.State = "failed"
		default:
			rec.State = "pending"
			rec.NextAttemptAt.Time = time.Now().Add(retryDelays[c.Attempts-1])
		}
	}
	if err := q.RecordSlackAttempt(ctx, rec); err != nil {
		return fmt.Errorf("record slack attempt: %w", err)
	}
	return nil
}

// trySlack posts the alert once; final means no retry would help.
func (h Webhooks) trySlack(ctx context.Context, consoleURL string, c workerstore.ClaimSlackDeliveriesRow, s workerstore.GetSlackSendRow) (final bool, err error) {
	sealed, err := h.Secrets.Open(s.UrlSealed, s.ChannelID)
	if err != nil {
		return false, errors.New("the channel's URL could not be read; add the channel again")
	}
	u, err := h.Guard.CheckURL(string(sealed))
	if err != nil {
		return true, err
	}
	a, err := alertFor(consoleURL, c.OrgID, "", s.Type, s.Data)
	if err != nil {
		return true, err
	}
	body, err := json.Marshal(map[string]string{"text": slackText(a.Heading, a.Summary, a.Details, a.Link, a.LinkLabel)})
	if err != nil {
		return true, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return true, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "PatchPilot-Webhooks/1")
	res, err := h.Client.Do(req)
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 128))
	switch {
	case res.StatusCode >= 200 && res.StatusCode < 300:
		return false, nil
	case res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500:
		return false, fmt.Errorf("the channel answered %s", res.Status)
	}
	// Slack says why in a word: no_service, channel_is_archived, invalid_token.
	return true, fmt.Errorf("the channel answered %s: %s", res.Status, printable(string(b)))
}

// slackText is the alert in Slack's mrkdwn: the heading in bold, what it means, the details and the link.
func slackText(heading, summary string, details [][2]string, link, label string) string {
	esc := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
	var b strings.Builder
	fmt.Fprintf(&b, "*%s*\n%s", esc.Replace(heading), esc.Replace(summary))
	for _, d := range details {
		fmt.Fprintf(&b, "\n%s: %s", esc.Replace(d[0]), esc.Replace(d[1]))
	}
	if link != "" {
		fmt.Fprintf(&b, "\n<%s|%s>", link, esc.Replace(label))
	}
	return b.String()
}
