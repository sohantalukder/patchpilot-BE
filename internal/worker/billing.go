package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/sohantalukder/patchpilot/internal/domain/billing"
	"github.com/sohantalukder/patchpilot/internal/store/workerstore"
)

// BillingSweepArgs processes webhook events still pending after a minute
// (a lost job, or one staff sent back for retry).
type BillingSweepArgs struct{}

// Kind names the job.
func (BillingSweepArgs) Kind() string { return "billing_sweep" }

// BillingReconcileArgs re-reads every live subscription from Paddle (ADR-0019 §6).
type BillingReconcileArgs struct{}

// Kind names the job.
func (BillingReconcileArgs) Kind() string { return "billing_reconcile" }

type billingJobs struct {
	pool *pgxpool.Pool
	pay  *billing.Paddle
	log  *slog.Logger
}

// rejected is a verified event we can't apply; it is marked failed for staff, not retried.
type rejected struct{ reason string }

func (r rejected) Error() string { return r.reason }

type eventWorker struct {
	river.WorkerDefaults[billing.EventArgs]
	billingJobs
}

func (w *eventWorker) Work(ctx context.Context, job *river.Job[billing.EventArgs]) error {
	return w.process(ctx, job.Args.EventID)
}

type sweepWorker struct {
	river.WorkerDefaults[BillingSweepArgs]
	billingJobs
}

func (w *sweepWorker) Work(ctx context.Context, _ *river.Job[BillingSweepArgs]) error {
	ids, err := workerstore.New(w.pool).PendingBillingEvents(ctx)
	if err != nil {
		return fmt.Errorf("pending billing events: %w", err)
	}
	for _, id := range ids {
		if err := w.process(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

// ProcessBillingEvent applies one stored webhook event now. pool must
// connect as pp_worker. The job and the sweep call the same code; tests call it directly.
func ProcessBillingEvent(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger, eventID string) error {
	return (&billingJobs{pool: pool, log: log}).process(ctx, eventID)
}

// process applies a pending event once: the event row stays locked until its
// outcome is stored, and an event that isn't pending is left alone.
func (w *billingJobs) process(ctx context.Context, eventID string) error {
	return pgx.BeginTxFunc(ctx, w.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		q := workerstore.New(tx)
		ev, err := q.LockBillingEvent(ctx, eventID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("lock billing event: %w", err)
		}
		if ev.Status != "pending" {
			return nil
		}
		status, reason := "processed", pgtype.Text{}
		err = pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error {
			ignored, err := apply(ctx, sp, ev.EventType, ev.Payload, "billing-"+eventID)
			if ignored {
				status = "ignored"
			}
			return err
		})
		var rej rejected
		switch {
		case errors.As(err, &rej) || errors.Is(err, billing.ErrBadEvent):
			status, reason = "failed", pgtype.Text{String: truncate(err.Error(), 200), Valid: true}
			w.log.WarnContext(ctx, "billing event rejected", "event_id", eventID, "type", ev.EventType, "reason", reason.String)
		case err != nil:
			return err
		}
		return q.FinishBillingEvent(ctx, workerstore.FinishBillingEventParams{EventID: eventID, Status: status, Error: reason})
	})
}

// apply dispatches an event's entity. It reports true for types PatchPilot doesn't use.
func apply(ctx context.Context, tx pgx.Tx, eventType string, payload []byte, ref string) (bool, error) {
	ev, err := billing.ParseEvent(payload)
	if err != nil {
		return false, err
	}
	kind, _, _ := strings.Cut(eventType, ".")
	switch kind {
	case "subscription":
		s, err := billing.ParseSubscription(ev.Data)
		if err != nil {
			return false, err
		}
		return false, applySubscription(ctx, tx, s, ref)
	case "transaction":
		t, err := billing.ParseTransaction(ev.Data)
		if err != nil {
			return false, err
		}
		return false, applyTransaction(ctx, tx, t)
	case "adjustment":
		a, err := billing.ParseAdjustment(ev.Data)
		if err != nil {
			return false, err
		}
		return false, applyAdjustment(ctx, tx, a)
	}
	return true, nil
}

// applySubscription stores s if it is newer than what is stored, and audits
// the change to the organization.
func applySubscription(ctx context.Context, tx pgx.Tx, s billing.SubscriptionUpdate, ref string) error {
	q := workerstore.New(tx)
	plan, err := q.PlanByPrice(ctx, pgtype.Text{String: s.PriceID, Valid: true})
	if errors.Is(err, pgx.ErrNoRows) {
		return rejected{"price " + s.PriceID + " isn't a published plan's price"}
	}
	if err != nil {
		return fmt.Errorf("plan by price: %w", err)
	}
	if err := setTenant(ctx, tx, s.OrgID.String()); err != nil {
		return err
	}
	n, err := q.UpsertSubscription(ctx, workerstore.UpsertSubscriptionParams{
		OrgID: s.OrgID, PlanID: plan.ID, Status: s.Status, ProviderSubscriptionID: s.ID, ProviderCustomerID: s.CustomerID,
		PeriodStart: optTimestamptz(s.PeriodStart), PeriodEnd: optTimestamptz(s.PeriodEnd), CancelAt: optTimestamptz(s.CancelAt),
		ProviderUpdatedAt: pgtype.Timestamptz{Time: s.UpdatedAt, Valid: true},
	})
	if err != nil {
		return dbRejection(err, "subscription")
	}
	if n == 0 {
		return nil
	}
	return q.InsertBillingAuditEvent(ctx, workerstore.InsertBillingAuditEventParams{OrgID: s.OrgID, Action: "billing.subscription." + s.Status, RequestID: truncate(ref, 64)})
}

func applyTransaction(ctx context.Context, tx pgx.Tx, t billing.TransactionUpdate) error {
	q := workerstore.New(tx)
	org := t.OrgID
	if org == uuid.Nil && t.SubscriptionID != "" {
		id, err := q.OrgOfSubscription(ctx, t.SubscriptionID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("org of subscription: %w", err)
		}
		org = id
	}
	if org == uuid.Nil {
		return rejected{"transaction names no organization and no known subscription"}
	}
	if err := setTenant(ctx, tx, org.String()); err != nil {
		return err
	}
	_, err := q.UpsertTransaction(ctx, workerstore.UpsertTransactionParams{
		ProviderTransactionID: t.ID, OrgID: org, ProviderSubscriptionID: pgtype.Text{String: t.SubscriptionID, Valid: t.SubscriptionID != ""},
		Status: t.Status, Currency: t.Currency, TotalMinor: t.TotalMinor, InvoiceNumber: pgtype.Text{String: t.InvoiceNumber, Valid: t.InvoiceNumber != ""},
		BilledAt: optTimestamptz(t.BilledAt), ProviderUpdatedAt: pgtype.Timestamptz{Time: t.UpdatedAt, Valid: true},
	})
	return dbRejection(err, "transaction")
}

func applyAdjustment(ctx context.Context, tx pgx.Tx, a billing.AdjustmentUpdate) error {
	q := workerstore.New(tx)
	org, err := q.OrgOfTransaction(ctx, a.TransactionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return rejected{"adjustment's transaction isn't recorded yet; retry after its transaction event"}
	}
	if err != nil {
		return fmt.Errorf("org of transaction: %w", err)
	}
	if err := setTenant(ctx, tx, org.String()); err != nil {
		return err
	}
	_, err = q.UpsertAdjustment(ctx, workerstore.UpsertAdjustmentParams{
		ProviderAdjustmentID: a.ID, OrgID: org, ProviderTransactionID: a.TransactionID, Action: a.Action, Status: a.Status,
		Currency: a.Currency, TotalMinor: a.TotalMinor, ProviderUpdatedAt: pgtype.Timestamptz{Time: a.UpdatedAt, Valid: true},
	})
	return dbRejection(err, "adjustment")
}

type reconcileWorker struct {
	river.WorkerDefaults[BillingReconcileArgs]
	billingJobs
}

func (w *reconcileWorker) Work(ctx context.Context, _ *river.Job[BillingReconcileArgs]) error {
	_, err := Reconcile(ctx, w.pool, w.pay, w.log)
	return err
}

// Reconcile re-reads every live subscription from Paddle and stores what is
// newer; it returns how many it checked. Without Paddle it does nothing.
// One subscription failing is logged and doesn't stop the others.
func Reconcile(ctx context.Context, pool *pgxpool.Pool, pay *billing.Paddle, log *slog.Logger) (int, error) {
	if pay == nil {
		return 0, nil
	}
	ids, err := workerstore.New(pool).LiveSubscriptions(ctx)
	if err != nil {
		return 0, fmt.Errorf("live subscriptions: %w", err)
	}
	failed := 0
	for _, id := range ids {
		s, err := pay.Subscription(ctx, id)
		if err == nil {
			err = pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{}, func(tx pgx.Tx) error { return applySubscription(ctx, tx, s, "reconcile") })
		}
		if err != nil {
			failed++
			log.WarnContext(ctx, "reconcile subscription failed", "subscription_id", id, "error", err)
		}
	}
	if failed > 0 {
		return len(ids), fmt.Errorf("reconcile: %d of %d subscriptions failed", failed, len(ids))
	}
	return len(ids), nil
}

// dbRejection turns constraint failures, which retrying won't fix, into a rejection.
func dbRejection(err error, what string) error {
	var pg *pgconn.PgError
	if !errors.As(err, &pg) {
		return err
	}
	switch pg.Code {
	case "23503":
		return rejected{what + " names an unknown organization"}
	case "23505":
		return rejected{what + " already belongs to another organization"}
	case "23514":
		return rejected{what + " has a value outside the allowed range"}
	}
	return err
}

func setTenant(ctx context.Context, tx pgx.Tx, orgID string) error {
	if _, err := tx.Exec(ctx, "SELECT set_config('app.org_id', $1, true)", orgID); err != nil {
		return fmt.Errorf("set tenant context: %w", err)
	}
	return nil
}

func optTimestamptz(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: !t.IsZero()}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
