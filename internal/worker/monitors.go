package worker

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/platform/db"
	"github.com/sohantalukder/patchpilot/internal/store/workerstore"
)

// MonitorAlertsArgs evaluates every monitor once (ADR-0048).
type MonitorAlertsArgs struct{}

// Kind names the job.
func (MonitorAlertsArgs) Kind() string { return "monitor_alerts" }

// InsertOpts runs it on the monitoring queue, after the inbox has committed the issues and counts it reads.
func (MonitorAlertsArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{Queue: monitorQueue} }

type monitorAlertsWorker struct {
	river.WorkerDefaults[MonitorAlertsArgs]
	pool *pgxpool.Pool
	log  *slog.Logger
}

func (w *monitorAlertsWorker) Work(ctx context.Context, _ *river.Job[MonitorAlertsArgs]) error {
	_, err := EvaluateMonitors(ctx, w.pool, w.log)
	return err
}

// firingEvent is a monitor.fired event's data; monitor_fire adds the app.
type firingEvent struct {
	Monitor struct {
		ID   uuid.UUID `json:"id"`
		Name string    `json:"name"`
		Kind string    `json:"kind"`
	} `json:"monitor"`
	// Level is fired, warning, critical or resolved; Reason why it fired.
	Level  string           `json:"level"`
	Reason string           `json:"reason"`
	Issue  *firingIssue     `json:"issue,omitzero"`
	Metric *metricEvent     `json:"metric,omitzero"`
	Paused []map[string]any `json:"paused,omitzero"`
}

// firingIssue is the issue an issue monitor fired for.
type firingIssue struct {
	Number   int32  `json:"number"`
	Type     string `json:"type"`
	Platform string `json:"platform"`
}

// metricEvent is a number monitor's reading when it changed level.
type metricEvent struct {
	Dataset       string   `json:"dataset"`
	Measure       string   `json:"measure"`
	Query         string   `json:"query,omitzero"`
	WindowMinutes int      `json:"windowMinutes"`
	Above         bool     `json:"above"`
	Value         float64  `json:"value"`
	Critical      float64  `json:"critical"`
	Warning       *float64 `json:"warning,omitzero"`
}

// EvaluateMonitors looks at every unmuted monitor of apps whose monitoring is
// on, fires what holds and returns how many firings it recorded. Each
// organization is one tenant transaction and each monitor a savepoint in it,
// so one failing monitor (a number query that times out) skips only itself.
// pool connects as pp_worker; the periodic job and tests call it.
func EvaluateMonitors(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger) (int, error) {
	orgs, err := workerstore.New(pool).MonitorOrgs(ctx, 1000)
	if err != nil {
		return 0, fmt.Errorf("monitor orgs: %w", err)
	}
	fired := 0
	var errs []error
	for _, org := range orgs {
		err := db.InTenantTx(ctx, pool, org, func(tx pgx.Tx) error {
			q := workerstore.New(tx)
			if _, err := q.DeleteOldMonitorFirings(ctx, org); err != nil {
				return err
			}
			if _, err := q.DeleteOldIssueSends(ctx, org); err != nil {
				return err
			}
			mons, err := q.DueMonitors(ctx, org)
			if err != nil {
				return err
			}
			for _, m := range mons {
				sp, err := tx.Begin(ctx)
				if err != nil {
					return err
				}
				n, err := evaluateMonitor(ctx, workerstore.New(sp), org, m)
				if err != nil {
					log.ErrorContext(ctx, "monitor not evaluated", "org_id", org, "monitor_id", m.ID, "error", err)
					if err := sp.Rollback(ctx); err != nil {
						return err
					}
					continue
				}
				if err := sp.Commit(ctx); err != nil {
					return err
				}
				fired += n
			}
			return nil
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("org %s: %w", org, err))
		}
	}
	return fired, errors.Join(errs...)
}

func evaluateMonitor(ctx context.Context, q *workerstore.Queries, org uuid.UUID, m workerstore.DueMonitorsRow) (int, error) {
	now, err := q.MonitorNow(ctx)
	if err != nil {
		return 0, err
	}
	ev := firingEvent{}
	ev.Monitor.ID, ev.Monitor.Name, ev.Monitor.Kind = m.ID, m.Name, m.Kind
	if m.Kind == monitor.KindIssue {
		var a monitor.IssueAlert
		if err := json.Unmarshal(m.Spec, &a); err != nil {
			return 0, fmt.Errorf("issue monitor spec: %w", err)
		}
		return issueFirings(ctx, q, org, m, a, ev, now)
	}
	var a monitor.MetricAlert
	if err := json.Unmarshal(m.Spec, &a); err != nil {
		return 0, fmt.Errorf("number monitor spec: %w", err)
	}
	return metricFiring(ctx, q, org, m, a, ev, now)
}

// issueFirings fires once for each issue that met a trigger since the last look, outside its quiet period.
func issueFirings(ctx context.Context, q *workerstore.Queries, org uuid.UUID, m workerstore.DueMonitorsRow, a monitor.IssueAlert, ev firingEvent, now pgtype.Timestamptz) (int, error) {
	matches, err := q.IssueMatches(ctx, workerstore.IssueMatchesParams{OrgID: org, AppID: m.AppID, MonitorID: m.ID, Since: m.CheckedAt,
		Triggers: a.Triggers, EventHours: int32(a.EventHours), EventCount: int64(a.EventCount), UserDays: int32(a.UserDays), UserCount: int64(a.UserCount),
		Priorities: nonNil(a.Priorities), Platform: a.Platform, UnhandledOnly: a.UnhandledOnly, QuietMinutes: m.QuietMinutes})
	if err != nil {
		return 0, fmt.Errorf("issue matches: %w", err)
	}
	for _, i := range matches {
		ev.Level, ev.Reason = "fired", i.Reason
		ev.Issue = &firingIssue{i.Number, i.Type, i.Platform}
		sent, err := fire(ctx, q, org, m, ev)
		if err != nil {
			return 0, err
		}
		if err := q.MarkIssueSent(ctx, workerstore.MarkIssueSentParams{OrgID: org, AppID: m.AppID, MonitorID: m.ID, IssueID: i.ID}); err != nil {
			return 0, err
		}
		if err := q.AddMonitorFiring(ctx, workerstore.AddMonitorFiringParams{OrgID: org, AppID: m.AppID, MonitorID: m.ID, Level: "fired", Reason: i.Reason,
			IssueNumber: pgtype.Int4{Int32: i.Number, Valid: true}, IssueType: pgtype.Text{String: clip(i.Type, 200), Valid: true}, Sent: sent, Paused: []byte("[]")}); err != nil {
			return 0, err
		}
	}
	return len(matches), q.SetMonitorChecked(ctx, workerstore.SetMonitorCheckedParams{OrgID: org, AppID: m.AppID, ID: m.ID, At: now})
}

// metricFiring reads the monitor's measure over its window and fires when its level changes.
func metricFiring(ctx context.Context, q *workerstore.Queries, org uuid.UUID, m workerstore.DueMonitorsRow, a monitor.MetricAlert, ev firingEvent, now pgtype.Timestamptz) (int, error) {
	value, rows, err := metricValue(ctx, q, org, m.AppID, a, now.Time)
	if err != nil {
		return 0, err
	}
	level := a.Level(m.Level, value, rows)
	if level == m.Level {
		return 0, q.SetMonitorChecked(ctx, workerstore.SetMonitorCheckedParams{OrgID: org, AppID: m.AppID, ID: m.ID, At: now})
	}
	if err := q.SetMonitorLevel(ctx, workerstore.SetMonitorLevelParams{OrgID: org, AppID: m.AppID, ID: m.ID, Level: level}); err != nil {
		return 0, err
	}
	ev.Level, ev.Reason = level, "threshold"
	if level == monitor.LevelOK {
		ev.Level = "resolved"
	}
	ev.Metric = &metricEvent{Dataset: a.Dataset, Measure: a.Measure, Query: a.Query, WindowMinutes: a.WindowMinutes, Above: a.Above,
		Value: value, Critical: a.Critical, Warning: a.Warning}
	quiet := false
	if level != monitor.LevelOK {
		last, err := q.LastFiringAt(ctx, workerstore.LastFiringAtParams{OrgID: org, AppID: m.AppID, MonitorID: m.ID, Level: level})
		if err != nil {
			return 0, err
		}
		quiet = last.Valid && now.Time.Sub(last.Time) < time.Duration(m.QuietMinutes)*time.Minute
	}
	paused := []byte("[]")
	if level == monitor.LevelCritical && m.PauseDeployments {
		if paused, err = q.PauseForMonitor(ctx, workerstore.PauseForMonitorParams{OrgID: org, AppID: m.AppID, Channel: a.Channel, Platform: a.Platform,
			RequestID: "monitor:" + m.ID.String()}); err != nil {
			return 0, fmt.Errorf("pause deployments: %w", err)
		}
		if err := json.Unmarshal(paused, &ev.Paused); err != nil {
			return 0, err
		}
	}
	sent := int32(0)
	if !quiet {
		if sent, err = fire(ctx, q, org, m, ev); err != nil {
			return 0, err
		}
	}
	return 1, q.AddMonitorFiring(ctx, workerstore.AddMonitorFiringParams{OrgID: org, AppID: m.AppID, MonitorID: m.ID, Level: ev.Level, Reason: ev.Reason,
		Value: pgtype.Float8{Float64: value, Valid: true}, Sent: sent, Quiet: quiet, Paused: paused})
}

// metricValue runs the monitor's Explore measure, ungrouped, over its window: the value and how many rows it covers.
func metricValue(ctx context.Context, q *workerstore.Queries, org, app uuid.UUID, a monitor.MetricAlert, now time.Time) (float64, int64, error) {
	if err := q.ExploreTimeout(ctx); err != nil {
		return 0, 0, err
	}
	since := pgtype.Timestamptz{Time: now.Add(-time.Duration(a.WindowMinutes) * time.Minute), Valid: true}
	var rows []workerstore.ExploreSessionsRow
	var err error
	switch a.Dataset {
	case "sessions":
		rows, err = q.ExploreSessions(ctx, workerstore.ExploreSessionsParams{OrgID: org, AppID: app, Since: since, Bucket: "hour", Terms: a.Terms, Measure: a.Measure})
	case "spans":
		var r []workerstore.ExploreSpansRow
		r, err = q.ExploreSpans(ctx, workerstore.ExploreSpansParams{OrgID: org, AppID: app, Since: since, Bucket: "hour", Terms: a.Terms, Measure: a.Measure})
		for _, x := range r {
			rows = append(rows, workerstore.ExploreSessionsRow(x))
		}
	case "metrics":
		var r []workerstore.ExploreMetricsRow
		r, err = q.ExploreMetrics(ctx, workerstore.ExploreMetricsParams{OrgID: org, AppID: app, Since: since, Bucket: "hour", Terms: a.Terms, Measure: a.Measure})
		for _, x := range r {
			rows = append(rows, workerstore.ExploreSessionsRow(x))
		}
	case "logs":
		var r []workerstore.ExploreLogsRow
		r, err = q.ExploreLogs(ctx, workerstore.ExploreLogsParams{OrgID: org, AppID: app, Since: since, Bucket: "hour", Terms: a.Terms, Measure: a.Measure})
		for _, x := range r {
			rows = append(rows, workerstore.ExploreSessionsRow(x))
		}
	default:
		return 0, 0, fmt.Errorf("number monitor dataset %q", a.Dataset)
	}
	if err != nil {
		return 0, 0, fmt.Errorf("explore %s: %w", a.Dataset, err)
	}
	for _, r := range rows {
		if r.Kind == "total" {
			return r.Value, r.N, nil
		}
	}
	return 0, 0, nil
}

// fire queues the event for the monitor's targets and returns how many deliveries it queued.
func fire(ctx context.Context, q *workerstore.Queries, org uuid.UUID, m workerstore.DueMonitorsRow, ev firingEvent) (int32, error) {
	data, err := json.Marshal(ev)
	if err != nil {
		return 0, err
	}
	n, err := q.FireMonitor(ctx, workerstore.FireMonitorParams{OrgID: org, AppID: m.AppID, Data: data, EmailTo: m.EmailTo, WebhookIds: m.WebhookIds, SlackIds: m.SlackIds})
	if err != nil {
		return 0, fmt.Errorf("fire monitor: %w", err)
	}
	return n, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
