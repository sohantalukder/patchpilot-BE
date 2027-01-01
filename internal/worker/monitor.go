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
	"github.com/sohantalukder/patchpilot/internal/store/workerstore"
)

// monitorQueue runs app monitoring jobs apart from OTA work (ADR-0036 §14).
const monitorQueue = "monitor"

// Sampling and caps (monitor-v1 "Issues"): an issue keeps at most
// keptPerHour full events an hour besides its first; an app opens at most
// newIssuesPerHour issues an hour, and errors past that join its overflow issue.
const (
	keptPerHour      = 20
	newIssuesPerHour = 100
	inboxBatch       = 200
	issueHourDays    = 90
)

// MonitorInboxArgs groups waiting errors into issues.
type MonitorInboxArgs struct{}

// Kind names the job.
func (MonitorInboxArgs) Kind() string { return "monitor_inbox" }

// InsertOpts puts the job on the monitoring queue.
func (MonitorInboxArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{Queue: monitorQueue} }

// MonitorDeletionsArgs deletes installations' records on request (ADR-0036 §27).
type MonitorDeletionsArgs struct{}

// Kind names the job.
func (MonitorDeletionsArgs) Kind() string { return "monitor_deletions" }

// InsertOpts puts the job on the monitoring queue.
func (MonitorDeletionsArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: monitorQueue}
}

// MonitorRetentionArgs drops hourly issue counts past 90 days and marks expired screenshots for deletion.
type MonitorRetentionArgs struct{}

// Kind names the job.
func (MonitorRetentionArgs) Kind() string { return "monitor_retention" }

// InsertOpts puts the job on the monitoring queue.
func (MonitorRetentionArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{Queue: monitorQueue}
}

type monitorJobs struct {
	pool    *pgxpool.Pool
	log     *slog.Logger
	lookups *Lookups
}

type monitorInboxWorker struct {
	river.WorkerDefaults[MonitorInboxArgs]
	monitorJobs
}

func (w *monitorInboxWorker) Work(ctx context.Context, _ *river.Job[MonitorInboxArgs]) error {
	_, err := DrainInbox(ctx, w.pool, w.log, w.lookups)
	return err
}

type monitorDeletionsWorker struct {
	river.WorkerDefaults[MonitorDeletionsArgs]
	monitorJobs
}

func (w *monitorDeletionsWorker) Work(ctx context.Context, _ *river.Job[MonitorDeletionsArgs]) error {
	_, err := DeleteInstallations(ctx, w.pool)
	return err
}

type monitorRetentionWorker struct {
	river.WorkerDefaults[MonitorRetentionArgs]
	monitorJobs
}

func (w *monitorRetentionWorker) Work(ctx context.Context, _ *river.Job[MonitorRetentionArgs]) error {
	orgs, err := workerstore.New(w.pool).IssueHourOrgs(ctx)
	if err != nil {
		return err
	}
	if err := expireScreenshots(ctx, w.pool); err != nil {
		return err
	}
	if err := expireFeedback(ctx, w.pool); err != nil {
		return err
	}
	before := pgtype.Timestamptz{Time: time.Now().AddDate(0, 0, -issueHourDays), Valid: true}
	for _, org := range orgs {
		if err := inTenant(ctx, w.pool, org, func(q *workerstore.Queries) error {
			_, err := q.PruneIssueHours(ctx, workerstore.PruneIssueHoursParams{OrgID: org, Before: before})
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

// DrainInbox groups up to 200 waiting errors per organization (100
// organizations a run) and returns how many it handled. pool connects as
// pp_worker; lookups reads source maps, and nil leaves frames as sent. The
// periodic job and tests call it.
func DrainInbox(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger, lookups *Lookups) (int, error) {
	orgs, err := workerstore.New(pool).InboxOrgs(ctx, 100)
	if err != nil {
		return 0, fmt.Errorf("inbox orgs: %w", err)
	}
	n := 0
	for _, org := range orgs {
		err := inTenant(ctx, pool, org, func(q *workerstore.Queries) error {
			rows, err := q.ClaimInbox(ctx, workerstore.ClaimInboxParams{OrgID: org, MaxRows: inboxBatch})
			if err != nil {
				return err
			}
			for _, r := range rows {
				if err := groupError(ctx, q, log, lookups, org, r); err != nil {
					return fmt.Errorf("error %s: %w", r.ID, err)
				}
				n++
			}
			return nil
		})
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// inboxSession is the part of an inbox row's session the issue and event need.
type inboxSession struct {
	AppVersion   string     `json:"app_version"`
	AppBuild     string     `json:"app_build"`
	UpdateID     *uuid.UUID `json:"update_id"`
	BundleDigest string     `json:"bundle_digest"`
	Channel      string     `json:"channel"`
}

// groupError does one inbox row's work in the caller's transaction (ADR-0036
// §14): group, open or join an issue, count, sample, record the installation,
// and delete the row. A new issue opened by a verified error emits issue.created.
func groupError(ctx context.Context, q *workerstore.Queries, log *slog.Logger, lookups *Lookups, org uuid.UUID, r workerstore.ClaimInboxRow) error {
	del := workerstore.DeleteInboxRowParams{OrgID: org, AppID: r.AppID, ID: r.ID}
	var e monitor.Error
	var sess inboxSession
	var dev struct {
		OSVersion string `json:"osVersion"`
	}
	if err := errors.Join(json.Unmarshal(r.Record, &e), json.Unmarshal(r.Session, &sess), json.Unmarshal(r.Device, &dev)); err != nil {
		log.Error("monitor inbox row is not readable; dropped", "app_id", r.AppID, "id", r.ID, "error", err)
		return q.DeleteInboxRow(ctx, del)
	}
	report := e.Report
	hold, err := applyReport(ctx, q, log, org, r, &e)
	if err != nil {
		return err
	}
	if hold.IsZero() {
		if hold, err = symbolicate(ctx, q, lookups, org, r, &e, sess.BundleDigest); err != nil {
			return err
		}
	}
	if !hold.IsZero() {
		return q.HoldInboxRow(ctx, workerstore.HoldInboxRowParams{OrgID: org, AppID: r.AppID, ID: r.ID, Until: pgtype.Timestamptz{Time: hold, Valid: true}})
	}
	if err := symbolicateAndroid(ctx, q, lookups, org, r, &e, sess.AppBuild); err != nil {
		return err
	}
	text, err := q.GroupingRules(ctx, workerstore.GroupingRulesParams{OrgID: org, AppID: r.AppID})
	if err != nil {
		return err
	}
	if rules, err := monitor.ParseRules(text); err == nil {
		monitor.ApplyRules(rules, &e)
	} else {
		log.Warn("monitor grouping rules not readable; error grouped without them", "app_id", r.AppID, "error", err)
	}
	if report != nil {
		if err := q.DeleteReport(ctx, workerstore.DeleteReportParams{OrgID: org, AppID: r.AppID, ID: report.ID}); err != nil {
			return err
		}
	}
	h := monitor.Group(&e)
	hashes := []string{h.App, h.Value}
	if h.System != "" {
		hashes = append(hashes, h.System)
	}
	rows, err := q.IssueHashes(ctx, workerstore.IssueHashesParams{OrgID: org, AppID: r.AppID, Hashes: hashes})
	if err != nil {
		return err
	}
	found := map[string]monitor.IssueRef{}
	for _, f := range rows {
		found[f.Hash] = monitor.IssueRef{Issue: f.IssueID.String(), Unsymbolicated: f.Unsymbolicated}
	}
	joined, clearMark := monitor.Join(h, found)
	e.Grouping = monitor.Explain(h, found)
	if r.Record, err = json.Marshal(e, json.Deterministic(true)); err != nil {
		return err
	}
	update := uuid.NullUUID{}
	if sess.UpdateID != nil {
		update = uuid.NullUUID{UUID: *sess.UpdateID, Valid: true}
	}
	typ, message, language, culprit := monitor.Summary(&e)
	issue := uuid.Nil
	opened, overflow := false, false
	if joined != "" {
		issue = uuid.MustParse(joined)
	} else {
		count, err := q.NewIssuesThisHour(ctx, workerstore.NewIssuesThisHourParams{OrgID: org, AppID: r.AppID})
		if err != nil {
			return err
		}
		p := workerstore.CreateIssueParams{OrgID: org, AppID: r.AppID, Type: typ, Message: message, Culprit: culprit, Language: language,
			Mechanism: e.Mechanism, Level: e.Level, Handled: e.Handled != nil && *e.Handled, Platform: r.Platform, Unsymbolicated: h.Unsymbolicated(),
			Seen: r.OccurredAt, AppVersion: sess.AppVersion, UpdateID: update}
		if count >= newIssuesPerHour {
			overflow = true
			if issue, err = q.OverflowIssue(ctx, workerstore.OverflowIssueParams{OrgID: org, AppID: r.AppID}); errors.Is(err, pgx.ErrNoRows) {
				p.Type, p.Message, p.Culprit, p.Unsymbolicated, p.Overflow = "PatchPilotTooManyIssues",
					fmt.Sprintf("More than %d new issues in one hour; the rest are counted here.", newIssuesPerHour), "", false, true
				err = nil
			}
			if err != nil {
				return err
			}
		}
		if issue == uuid.Nil {
			if issue, err = uuid.NewV7(); err != nil {
				return err
			}
			p.ID = issue
			if _, err := q.CreateIssue(ctx, p); err != nil {
				return err
			}
			opened = !overflow
			if opened {
				if err := autoAssign(ctx, q, org, r.AppID, issue, &e, typ); err != nil {
					return err
				}
			}
		}
	}
	if !overflow {
		for kind, hash := range map[string]string{"app": h.App, "system": h.System, "value": h.Value} {
			if _, ok := found[hash]; hash != "" && !ok {
				if err := q.AddIssueHash(ctx, workerstore.AddIssueHashParams{OrgID: org, AppID: r.AppID, Hash: hash, Kind: kind, IssueID: issue}); err != nil {
					return err
				}
			}
		}
	}
	verified := int32(0)
	if r.Verified {
		verified = 1
	}
	ev, err := q.AddIssueEvent(ctx, workerstore.AddIssueEventParams{OrgID: org, AppID: r.AppID, ID: issue, Verified: verified, Seen: r.OccurredAt,
		AppVersion: sess.AppVersion, UpdateID: update, Platform: r.Platform, ClearMark: clearMark})
	if err != nil {
		return err
	}
	hour := pgtype.Timestamptz{Time: r.OccurredAt.Time.UTC().Truncate(time.Hour), Valid: true}
	kept, err := q.AddIssueHour(ctx, workerstore.AddIssueHourParams{OrgID: org, AppID: r.AppID, IssueID: issue, Hour: hour, Verified: verified})
	if err != nil {
		return err
	}
	day := pgtype.Date{Time: r.OccurredAt.Time.UTC().Truncate(24 * time.Hour), Valid: true}
	if err := q.AddIssueInstallation(ctx, workerstore.AddIssueInstallationParams{OrgID: org, AppID: r.AppID, Day: day, IssueID: issue,
		InstallationHash: r.InstallationHash, Verified: r.Verified}); err != nil {
		return err
	}
	if opened || kept < keptPerHour {
		if err := q.InsertErrorEvent(ctx, workerstore.InsertErrorEventParams{OrgID: org, AppID: r.AppID, RetentionDays: r.RetentionDays,
			Day: pgtype.Date{Time: time.Now().UTC().Truncate(24 * time.Hour), Valid: true}, ID: r.ID, IssueID: issue, OccurredAt: r.OccurredAt,
			ReceivedAt: r.ReceivedAt, InstallationHash: r.InstallationHash, SessionID: r.SessionID, Platform: r.Platform, Verified: r.Verified,
			SdkName: r.SdkName, SdkVersion: r.SdkVersion, AppVersion: sess.AppVersion, UpdateID: update,
			Channel: pgtype.Text{String: sess.Channel, Valid: sess.Channel != ""}, OsVersion: pgtype.Text{String: dev.OSVersion, Valid: dev.OSVersion != ""},
			Session: r.Session, Device: r.Device, Record: r.Record}); err != nil {
			return err
		}
		if err := q.KeepIssueHour(ctx, workerstore.KeepIssueHourParams{OrgID: org, AppID: r.AppID, IssueID: issue, Hour: hour}); err != nil {
			return err
		}
	} else if e.Screenshot != nil {
		if err := q.PurgeErrorAttachments(ctx, workerstore.PurgeErrorAttachmentsParams{OrgID: org, AppID: r.AppID, ErrorID: r.ID}); err != nil {
			return err
		}
	}
	if err := q.DeleteInboxRow(ctx, del); err != nil {
		return err
	}
	if !opened || !r.Verified {
		return nil
	}
	return q.EmitIssueCreated(ctx, workerstore.EmitIssueCreatedParams{OrgID: org, AppID: r.AppID, IssueID: issue, Number: ev.Number, Type: ev.Type, Platform: r.Platform})
}

// reportRecheck is how soon an error waiting for its OS report is looked at
// again; the report usually follows its record within seconds.
const reportRecheck = 15 * time.Second

// applyReport fills an exit record from its OS report (monitor-v1 "Exit
// records") and drops the report member. hold is set while the report is
// still due, up to symbolHold after the error arrived, and is at most
// reportRecheck away. A report that never
// came, or doesn't parse, leaves the error as the device sent it. The caller
// deletes the report once the error is grouped.
func applyReport(ctx context.Context, q *workerstore.Queries, log *slog.Logger, org uuid.UUID, r workerstore.ClaimInboxRow, e *monitor.Error) (hold time.Time, err error) {
	if e.Report == nil {
		return time.Time{}, nil
	}
	rep, err := q.ErrorReport(ctx, workerstore.ErrorReportParams{OrgID: org, AppID: r.AppID, ID: e.Report.ID, ErrorID: r.ID})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return time.Time{}, err
	case rep.Raw == nil:
		if until := r.ReceivedAt.Time.Add(symbolHold); time.Now().Before(until) {
			if next := time.Now().Add(reportRecheck); next.Before(until) {
				return next, nil
			}
			return until, nil
		}
	default:
		if err := monitor.ApplyReport(e, e.Report.Kind, rep.Raw); err != nil {
			log.Warn("monitor OS report not readable; error kept as sent", "app_id", r.AppID, "id", r.ID, "kind", e.Report.Kind, "error", err)
		}
	}
	e.Report = nil
	return time.Time{}, nil
}

// DeleteInstallations carries out up to 100 deletion requests per
// organization and returns how many it did.
func DeleteInstallations(ctx context.Context, pool *pgxpool.Pool) (int, error) {
	orgs, err := workerstore.New(pool).DeletionOrgs(ctx, 100)
	if err != nil {
		return 0, fmt.Errorf("deletion orgs: %w", err)
	}
	n := 0
	for _, org := range orgs {
		err := inTenant(ctx, pool, org, func(q *workerstore.Queries) error {
			rows, err := q.PendingDeletions(ctx, workerstore.PendingDeletionsParams{OrgID: org, MaxRows: 100})
			if err != nil {
				return err
			}
			for _, r := range rows {
				logs := workerstore.DeleteInstallationLogsParams{OrgID: org, AppID: r.AppID, InstallationHash: r.InstallationHash}
				if err := errors.Join(q.DeleteInstallationLogs(ctx, logs),
					q.DeleteInstallationSpans(ctx, workerstore.DeleteInstallationSpansParams(logs)),
					q.DeleteInstallationMetrics(ctx, workerstore.DeleteInstallationMetricsParams(logs)),
					q.DeleteInstallationProfiles(ctx, workerstore.DeleteInstallationProfilesParams(logs)),
					q.DeleteInstallationFeedback(ctx, workerstore.DeleteInstallationFeedbackParams(logs)),
					q.MarkInstallationReleaseDays(ctx, workerstore.MarkInstallationReleaseDaysParams(logs)),
					q.DeleteInstallationSessions(ctx, workerstore.DeleteInstallationSessionsParams(logs)),
					q.DeleteInstallationReleaseRows(ctx, workerstore.DeleteInstallationReleaseRowsParams(logs)),
					q.DeleteInstallationEvents(ctx, workerstore.DeleteInstallationEventsParams(logs)),
					q.DeleteInstallationInbox(ctx, workerstore.DeleteInstallationInboxParams(logs)),
					q.PurgeInstallationAttachments(ctx, workerstore.PurgeInstallationAttachmentsParams(logs)),
					q.DeleteDeletionRequest(ctx, workerstore.DeleteDeletionRequestParams(logs))); err != nil {
					return err
				}
				n++
			}
			return nil
		})
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// autoAssign assigns a new issue to the member the app's ownership rules name, when the app turned auto-assign on
// (ADR-0052 §4). The top in-app frame's file and the exception type pick the rule.
func autoAssign(ctx context.Context, q *workerstore.Queries, org, app, issue uuid.UUID, e *monitor.Error, typ string) error {
	raw, err := q.AutoAssignRules(ctx, workerstore.AutoAssignRulesParams{OrgID: org, AppID: app})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var rules []monitor.OwnerRule
	if err := json.Unmarshal(raw, &rules); err != nil {
		return fmt.Errorf("ownership owners: %w", err)
	}
	i := monitor.Owner(rules, monitor.TopAppFile(e), typ)
	if i < 0 {
		return nil
	}
	id, err := uuid.Parse(rules[i].Identity)
	if err != nil {
		return nil
	}
	_, err = q.IssueAutoAssign(ctx, workerstore.IssueAutoAssignParams{OrgID: org, AppID: app, IssueID: issue, IdentityID: id})
	return err
}

// expireFeedback deletes feedback past 90 days in each organization that has some (ADR-0057 §3).
func expireFeedback(ctx context.Context, pool *pgxpool.Pool) error {
	orgs, err := workerstore.New(pool).OldFeedbackOrgs(ctx)
	if err != nil {
		return err
	}
	for _, org := range orgs {
		if err := inTenant(ctx, pool, org, func(q *workerstore.Queries) error {
			_, err := q.DeleteOldFeedback(ctx, org)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}
