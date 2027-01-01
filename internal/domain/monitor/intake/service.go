package intake

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sohantalukder/patchpilot/internal/domain/billing"
	"github.com/sohantalukder/patchpilot/internal/platform/db"
	"github.com/sohantalukder/patchpilot/internal/store/ingeststore"
)

// Monitoring states, in rising order of how much they stop.
const (
	On     = "on"
	Paused = "paused"
	Off    = "off"
)

var stateRank = map[string]int{On: 0, Paused: 1, Off: 2}

// TestErrorFingerprint marks the error sendTestError sends; the Setup screen waits for one.
const TestErrorFingerprint = "patchpilot-test-error"

// dailyCaps are records per app per UTC day by plan code (ADR-0036 §16); an
// unknown code gets the free cap. Logs may use logShare of a cap, so errors
// and sessions always have the rest.
var dailyCaps = map[string]int64{billing.FreePlan: 10_000, "starter": 100_000, "pro": 500_000, "business": 2_000_000}

const logShare = 0.8

// spanShare is the share of a cap spans may use (ADR-0045).
const spanShare = 0.4

// Config answer expiry: a day for a known app, an hour for an unknown one (monitor-v1).
const (
	knownExpiry   = 24 * time.Hour
	unknownExpiry = time.Hour
)

// Service answers ingest-api's two calls.
type Service struct {
	pool *pgxpool.Pool
	keys monitor.Keys
	now  func() time.Time
}

// NewService uses pool, which must connect as pp_ingest_api.
func NewService(pool *pgxpool.Pool, keys monitor.Keys) *Service {
	return &Service{pool: pool, keys: keys, now: time.Now}
}

// Capture is what the app's console settings allow the monitor.SDK to capture.
type Capture struct {
	Screenshot bool `json:"screenshot"`
	Video      bool `json:"video"`
	Taps       bool `json:"taps"`
	// Traces is the share of traces the SDK sends, 0 to 1 (since U5, ADR-0045).
	Traces float32 `json:"traces"`
	// Replays is the share of sessions the SDK records, 0 to 1, with Video on (since S10, ADR-0056).
	Replays float32 `json:"replays"`
	// Profiles is the share of sampled traces the SDK profiles, 0 to 1 (since S13, ADR-0058).
	Profiles float32 `json:"profiles"`
}

// ConfigAnswer is the answer to a config call. monitor.Token is "" for an unknown app.
type ConfigAnswer struct {
	Monitoring        string
	Capture           Capture
	LaunchCrashWaitMs int
	Token             string
	ExpiresAt         time.Time
}

// app is what the database says about the app a request names.
type app struct {
	known      bool
	monitoring string
	capture    Capture
	waitMs     int
	stops      []ingeststore.MonitoringStopsRow
	// scrub are the app's scrubbing rules; recordCountry whether errors keep the batch's country (ADR-0051).
	scrub         monitor.ScrubRules
	recordCountry bool
}

// load reads the app's state. An unknown or deleted app is paused, never
// off, so a registration gap can't make devices delete what they hold.
func load(ctx context.Context, q *ingeststore.Queries, org, appID uuid.UUID, platform string) (app, error) {
	live, err := q.AppLive(ctx, ingeststore.AppLiveParams{OrgID: org, AppID: appID, Platform: platform})
	if err != nil || !live {
		return app{monitoring: Paused}, err
	}
	return settings(ctx, q, org, appID)
}

// settings reads a live app's monitoring settings and stops.
func settings(ctx context.Context, q *ingeststore.Queries, org, appID uuid.UUID) (app, error) {
	a := app{known: true, monitoring: Paused, waitMs: 2000}
	row, err := q.MonitoringSettings(ctx, ingeststore.MonitoringSettingsParams{OrgID: org, AppID: appID})
	switch {
	case err == nil:
		a.monitoring, a.waitMs = row.Monitoring, int(row.LaunchCrashWaitMs)
		a.capture = Capture{Screenshot: row.CaptureScreenshot, Video: row.CaptureVideo, Taps: row.CaptureTaps, Traces: row.TraceSampleRate, Replays: row.ReplaySampleRate, Profiles: row.ProfileSampleRate}
		a.recordCountry = row.RecordCountry
		// Rules were checked when saved; a text that no longer parses scrubs nothing rather than refusing records.
		a.scrub, _ = monitor.ParseScrubRules(row.ScrubRules)
	case !errors.Is(err, pgx.ErrNoRows):
		return app{}, err
	}
	a.stops, err = q.MonitoringStops(ctx, ingeststore.MonitoringStopsParams{OrgID: org, AppID: appID})
	return a, err
}

// state is the app's monitoring state for code at appVersion on osVersion with sdk.
func (a app) state(appVersion, osVersion string, sdk monitor.SDK) string {
	out := a.monitoring
	for _, s := range a.stops {
		match := (s.Dimension == "app_version" && s.Value == appVersion) || (s.Dimension == "os_version" && s.Value == osVersion) ||
			(s.Dimension == "sdk_version" && s.Value == sdk.Name+"@"+sdk.Version)
		if match && stateRank[s.Monitoring] > stateRank[out] {
			out = s.Monitoring
		}
	}
	return out
}

// Config answers a config call and issues the installation's token, keeping
// the first-seen day of a valid token it was given.
func (s *Service) Config(ctx context.Context, r monitor.ConfigRequest) (ConfigAnswer, error) {
	now := s.now().UTC()
	var a app
	err := db.InTenantTx(ctx, s.pool, r.Org, func(tx pgx.Tx) error {
		var err error
		q := ingeststore.New(tx)
		if a, err = load(ctx, q, r.Org, r.App, r.Platform); err != nil || !a.known {
			return err
		}
		return q.MarkSDKSeen(ctx, ingeststore.MarkSDKSeenParams{OrgID: r.Org, AppID: r.App})
	})
	if err != nil {
		return ConfigAnswer{}, fmt.Errorf("monitor config: %w", err)
	}
	if !a.known {
		return ConfigAnswer{Monitoring: Paused, ExpiresAt: now.Add(unknownExpiry)}, nil
	}
	today := now.Truncate(24 * time.Hour)
	t := monitor.Token{Org: r.Org, App: r.App, Installation: r.Installation, FirstSeen: today, IssuedDay: today}
	if old, ok := s.keys.Verify(r.Token, r.Org, r.App, r.Installation, now); ok {
		t.FirstSeen = old.FirstSeen
	}
	return ConfigAnswer{
		Monitoring: a.state(r.AppVersion, r.OSVersion, r.SDK), Capture: a.capture, LaunchCrashWaitMs: a.waitMs,
		Token: s.keys.Issue(t), ExpiresAt: now.Add(knownExpiry),
	}, nil
}

// ErrNoToken means a delete call carried no token valid for its installation.
var ErrNoToken = errors.New("monitor: no valid installation token")

// Delete queues the deletion of an installation's stored records (ADR-0036
// §27, monitor-v1 "delete"). It needs the installation's token, so nobody
// else can erase it. An unknown app has nothing to delete.
func (s *Service) Delete(ctx context.Context, r monitor.ConfigRequest) error {
	if _, ok := s.keys.Verify(r.Token, r.Org, r.App, r.Installation, s.now().UTC()); !ok {
		return ErrNoToken
	}
	err := db.InTenantTx(ctx, s.pool, r.Org, func(tx pgx.Tx) error {
		q := ingeststore.New(tx)
		if live, err := q.AppLive(ctx, ingeststore.AppLiveParams{OrgID: r.Org, AppID: r.App, Platform: r.Platform}); err != nil || !live {
			return err
		}
		return q.RequestDeletion(ctx, ingeststore.RequestDeletionParams{OrgID: r.Org, AppID: r.App, InstallationHash: s.keys.InstallationHash(r.Org, r.Installation)})
	})
	if err != nil {
		return fmt.Errorf("monitor delete: %w", err)
	}
	return nil
}

// Answer counts what happened to a batch's records; the counts add up to the records sent.
type Answer struct {
	Accepted, Duplicate, Invalid, Refused int
	Monitoring                            string
}

// counts tallies outcomes by kind for monitor_ingest_daily.
type counts map[[2]string]int64

func (c counts) add(kind, outcome string) { c[[2]string{kind, outcome}]++ }

// Records stores a decoded batch (monitor-v1 "What the server does with a
// batch", steps 3 to 9). An error means nothing was stored: answer 503 and
// the device keeps the batch.
// Records stores a batch. country is the ISO code of the batch's address, "" when unknown; it is kept with errors
// only when the app records country (ADR-0051 §5).
func (s *Service) Records(ctx context.Context, b monitor.Batch, country string) (Answer, error) {
	now := s.now().UTC()
	var out Answer
	err := db.InTenantTx(ctx, s.pool, b.Org, func(tx pgx.Tx) error {
		var err error
		out, err = s.records(ctx, ingeststore.New(tx), b, country, now)
		return err
	})
	if err != nil {
		return Answer{}, fmt.Errorf("monitor records: %w", err)
	}
	return out, nil
}

func (s *Service) records(ctx context.Context, q *ingeststore.Queries, b monitor.Batch, country string, now time.Time) (Answer, error) {
	a, err := load(ctx, q, b.Org, b.App, b.Platform)
	if err != nil {
		return Answer{}, err
	}
	osVersion, _ := b.Device["osVersion"].(string)
	out := Answer{Monitoring: a.state(b.Sessions[0].Code.AppVersion, osVersion, b.SDK)}
	if !a.known || a.monitoring != On {
		out.Refused = len(b.Records)
		return out, nil
	}
	today := pgtype.Date{Time: now.Truncate(24 * time.Hour), Valid: true}
	plan, retention, err := orgPlan(ctx, q, b.Org, now)
	if err != nil {
		return Answer{}, err
	}
	tally := counts{}
	ids := []uuid.UUID{b.ID}
	for _, r := range b.Records {
		if r.Invalid {
			out.Invalid++
			tally.add(cmp.Or(r.Kind, "unknown"), "invalid")
			continue
		}
		ids = append(ids, r.ID)
	}
	claimed, err := q.ClaimIDs(ctx, ingeststore.ClaimIDsParams{OrgID: b.Org, AppID: b.App, Day: today, Ids: ids})
	if err != nil {
		return Answer{}, err
	}
	fresh := make(map[uuid.UUID]bool, len(claimed))
	for _, id := range claimed {
		fresh[id] = true
	}
	if fresh[b.ID] {
		for reason, n := range b.Dropped {
			if n > 0 {
				tally[[2]string{"dropped", reason}] += n
			}
		}
	}
	used, err := q.AcceptedToday(ctx, ingeststore.AcceptedTodayParams{OrgID: b.Org, AppID: b.App, Day: today})
	if err != nil {
		return Answer{}, err
	}
	limit := dailyCaps[plan]
	if limit == 0 {
		limit = dailyCaps[billing.FreePlan]
	}
	verified := false
	if b.Token != "" {
		_, verified = s.keys.Verify(b.Token, b.Org, b.App, b.Installation, now)
	}
	var logs []logRow
	var spans []spanRow
	var metrics []metricRow
	var feedback []feedbackRow
	var profiles []profileRow
	var errs []errorRow
	var slots []slot
	testError := false
	sessions := map[int]*sessionRow{}
	errored := map[int]sessionKey{}
	var spanRecords []monitor.Record
	for _, r := range b.Records {
		if r.Invalid {
			continue
		}
		if !fresh[r.ID] || r.ID == b.ID {
			out.Duplicate++
			tally.add(r.Kind, "duplicate")
			continue
		}
		delete(fresh, r.ID)
		sess := b.Sessions[r.Session]
		capped := used >= limit || (r.Kind == "log" && float64(used) >= logShare*float64(limit)) ||
			((r.Kind == "span" || r.Kind == "metric" || r.Kind == "profile") && float64(used) >= spanShare*float64(limit))
		if capped || a.state(sess.Code.AppVersion, osVersion, b.SDK) != On {
			out.Refused++
			tally.add(r.Kind, "refused")
			continue
		}
		used++
		out.Accepted++
		tally.add(r.Kind, "accepted")
		switch r.Kind {
		case "log":
			a.scrub.Log(r.Log)
			logs = append(logs, newLogRow(r, sess))
		case "span":
			a.scrub.Span(r.Span)
			spans = append(spans, newSpanRow(r, sess))
			spanRecords = append(spanRecords, r)
		case "error":
			if r.Error.Screenshot != nil && (!a.capture.Screenshot || !verified) {
				r.Error.Screenshot = nil
			}
			if r.Error.Frames != nil && (!a.capture.Video || !verified) {
				r.Error.Frames = nil
			}
			if sh := r.Error.Screenshot; sh != nil {
				slots = append(slots, slot{ID: sh.ID, ErrorID: r.ID, Kind: monitor.KindScreenshot, Width: sh.Width, Height: sh.Height})
			}
			if f := r.Error.Frames; f != nil {
				slots = append(slots, framesSlot(r.ID, f))
			}
			if r.Error.Report != nil && !verified {
				r.Error.Report = nil
			}
			if rep := r.Error.Report; rep != nil {
				slots = append(slots, slot{ID: rep.ID, ErrorID: r.ID, Kind: rep.Kind})
			}
			for _, f := range r.Error.Attachments {
				slots = append(slots, slot{ID: f.ID, ErrorID: r.ID, Kind: monitor.KindFile, Name: f.Name, ContentType: f.ContentType})
			}
			a.scrub.Error(r.Error)
			if a.recordCountry {
				r.Error.Country = country
			}
			row, err := s.newErrorRow(r, sess, b.Org, a.capture.Taps)
			if err != nil {
				return Answer{}, err
			}
			errs = append(errs, row)
			errored[r.Session] = sessionKey{StartedDay: sess.StartedAt.UTC().Format(time.DateOnly), ID: sess.ID}
			testError = testError || slices.Contains(r.Error.Fingerprint, TestErrorFingerprint)
		case "metric":
			a.scrub.Metric(r.Metric)
			metrics = append(metrics, metricRow{ID: r.ID, OccurredAt: r.Time, SessionID: sess.ID, AppVersion: sess.Code.AppVersion,
				AppBuild: sess.Code.AppBuild, Channel: sess.Channel, Name: r.Metric.Name, Type: r.Metric.Type, Value: r.Metric.Value,
				Unit: r.Metric.Unit, Tags: r.Metric.Tags})
		case "profile":
			body, err := json.Marshal(map[string]any{"frames": r.Profile.Frames, "samples": r.Profile.Samples})
			if err != nil {
				return Answer{}, err
			}
			profiles = append(profiles, profileRow{ID: r.ID, OccurredAt: r.Time, SessionID: sess.ID, AppVersion: sess.Code.AppVersion,
				AppBuild: sess.Code.AppBuild, Channel: sess.Channel, TraceID: r.Profile.TraceID, Screen: r.Profile.Screen,
				DurationMs: r.Profile.DurationMs(), Profile: body})
		case "feedback":
			fb := r.Feedback
			feedback = append(feedback, feedbackRow{ID: r.ID, OccurredAt: r.Time, SessionID: sess.ID, AppVersion: sess.Code.AppVersion,
				AppBuild: sess.Code.AppBuild, Channel: sess.Channel, Message: fb.Message, Name: fb.Name, Email: fb.Email, ErrorID: fb.Error})
		case "replay":
			if verified && a.capture.Video && a.capture.Replays > 0 {
				sl := framesSlot(r.ID, &r.Replay.Frames)
				sl.Kind, sl.SessionID, sl.Segment, sl.SegmentAt = monitor.KindReplay, sess.ID, &r.Replay.Segment, r.Time
				for _, it := range r.Replay.Frames.Items {
					sl.FrameTimes = append(sl.FrameTimes, it.T)
				}
				slots = append(slots, sl)
			}
		case "session":
			addSession(sessions, r, sess)
		}
	}
	hash := s.keys.InstallationHash(b.Org, b.Installation)
	device, err := json.Marshal(b.Device, json.Deterministic(true))
	if err != nil {
		return Answer{}, err
	}
	perf, err := s.performanceRows(&b, spanRecords, a.capture.Taps)
	if err != nil {
		return Answer{}, err
	}
	errs = append(errs, perf...)
	if len(logs) > 0 {
		p := ingeststore.InsertLogsParams{OrgID: b.Org, AppID: b.App, RetentionDays: retention, Day: today, InstallationHash: hash,
			Platform: b.Platform, Verified: verified, SdkName: b.SDK.Name, SdkVersion: b.SDK.Version, Device: device}
		if p.Records, err = json.Marshal(logs); err != nil {
			return Answer{}, err
		}
		if err := q.InsertLogs(ctx, p); err != nil {
			return Answer{}, err
		}
	}
	if len(spans) > 0 {
		p := ingeststore.InsertSpansParams{OrgID: b.Org, AppID: b.App, RetentionDays: retention, Day: today, InstallationHash: hash,
			Platform: b.Platform, Verified: verified, SdkName: b.SDK.Name, SdkVersion: b.SDK.Version, Device: device}
		if p.Records, err = json.Marshal(spans); err != nil {
			return Answer{}, err
		}
		if err := q.InsertSpans(ctx, p); err != nil {
			return Answer{}, err
		}
	}
	if len(profiles) > 0 {
		p := ingeststore.InsertProfilesParams{OrgID: b.Org, AppID: b.App, RetentionDays: retention, Day: today, InstallationHash: hash, Platform: b.Platform}
		if p.Records, err = json.Marshal(profiles); err != nil {
			return Answer{}, err
		}
		if err := q.InsertProfiles(ctx, p); err != nil {
			return Answer{}, err
		}
	}
	if len(feedback) > 0 {
		p := ingeststore.InsertFeedbackParams{OrgID: b.Org, AppID: b.App, InstallationHash: hash, Platform: b.Platform}
		if p.Records, err = json.Marshal(feedback); err != nil {
			return Answer{}, err
		}
		if err := q.InsertFeedback(ctx, p); err != nil {
			return Answer{}, err
		}
	}
	if len(metrics) > 0 {
		p := ingeststore.InsertMetricsParams{OrgID: b.Org, AppID: b.App, RetentionDays: retention, Day: today, InstallationHash: hash,
			Platform: b.Platform, Verified: verified, Device: device}
		if p.Records, err = json.Marshal(metrics); err != nil {
			return Answer{}, err
		}
		if err := q.InsertMetrics(ctx, p); err != nil {
			return Answer{}, err
		}
	}
	if len(errs) > 0 {
		p := ingeststore.InsertErrorsParams{OrgID: b.Org, AppID: b.App, RetentionDays: retention, InstallationHash: hash,
			Platform: b.Platform, Verified: verified, SdkName: b.SDK.Name, SdkVersion: b.SDK.Version, Device: device}
		if p.Errors, err = json.Marshal(errs); err != nil {
			return Answer{}, err
		}
		if err := q.InsertErrors(ctx, p); err != nil {
			return Answer{}, err
		}
	}
	if len(slots) > 0 {
		p := ingeststore.OpenAttachmentsParams{OrgID: b.Org, AppID: b.App, InstallationHash: hash}
		if p.Slots, err = json.Marshal(slots); err != nil {
			return Answer{}, err
		}
		if err := q.OpenAttachments(ctx, p); err != nil {
			return Answer{}, err
		}
	}
	if testError {
		if err := q.MarkTestError(ctx, ingeststore.MarkTestErrorParams{OrgID: b.Org, AppID: b.App}); err != nil {
			return Answer{}, err
		}
	}
	if len(sessions) > 0 {
		rows := make([]*sessionRow, 0, len(sessions))
		for _, r := range sessions {
			rows = append(rows, r)
		}
		p := ingeststore.UpsertSessionsParams{OrgID: b.Org, AppID: b.App, InstallationHash: hash, Platform: b.Platform, Verified: verified}
		if p.Sessions, err = json.Marshal(rows); err != nil {
			return Answer{}, err
		}
		if err := q.UpsertSessions(ctx, p); err != nil {
			return Answer{}, err
		}
	}
	if err := markReleaseHealth(ctx, q, b.Org, b.App, sessions, errored); err != nil {
		return Answer{}, err
	}
	return out, addCounts(ctx, q, b.Org, b.App, today, tally)
}

// orgPlan is the organization's effective plan code and its monitoring
// retention class: the plan's days, rounded up to 7, 30 or 90.
func orgPlan(ctx context.Context, q *ingeststore.Queries, org uuid.UUID, now time.Time) (string, int16, error) {
	code, days := billing.FreePlan, int32(0)
	row, err := q.OrgPlan(ctx, org)
	switch {
	case err == nil && (billing.Subscription{Status: row.Status, PastDueSince: row.PastDueSince.Time}).Paying(now):
		code, days = row.Code, row.RetentionDays
	case err != nil && !errors.Is(err, pgx.ErrNoRows):
		return "", 0, err
	}
	if code == billing.FreePlan {
		if days, err = q.FreePlanRetention(ctx); err != nil {
			return "", 0, err
		}
	}
	switch {
	case days <= 7:
		return code, 7, nil
	case days <= 30:
		return code, 30, nil
	}
	return code, 90, nil
}

// addCounts writes the tally in key order, so concurrent batches lock rows in the same order.
func addCounts(ctx context.Context, q *ingeststore.Queries, org, appID uuid.UUID, day pgtype.Date, tally counts) error {
	type row struct {
		Kind    string `json:"kind"`
		Outcome string `json:"outcome"`
		N       int64  `json:"n"`
	}
	rows := make([]row, 0, len(tally))
	for k, n := range tally {
		rows = append(rows, row{k[0], k[1], n})
	}
	slices.SortFunc(rows, func(x, y row) int { return cmp.Or(cmp.Compare(x.Kind, y.Kind), cmp.Compare(x.Outcome, y.Outcome)) })
	b, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	return q.AddCounts(ctx, ingeststore.AddCountsParams{OrgID: org, AppID: appID, Day: day, Counts: b})
}

// codeColumns are the code a session ran, as stored on each row.
type codeColumns struct {
	AppVersion   string    `json:"app_version"`
	AppBuild     string    `json:"app_build"`
	UpdateID     uuid.UUID `json:"update_id,omitzero"`
	BundleDigest string    `json:"bundle_digest,omitzero"`
	DartBuildID  string    `json:"dart_build_id,omitzero"`
	Channel      string    `json:"channel,omitzero"`
	Debug        bool      `json:"debug"`
}

func columnsOf(s monitor.Session) codeColumns {
	return codeColumns{AppVersion: s.Code.AppVersion, AppBuild: s.Code.AppBuild, UpdateID: s.Code.UpdateID,
		BundleDigest: s.Code.BundleDigest, DartBuildID: s.Code.DartBuildID, Channel: s.Channel, Debug: s.Code.Debug}
}

type logRow struct {
	ID         uuid.UUID      `json:"id"`
	OccurredAt time.Time      `json:"occurred_at"`
	SessionID  uuid.UUID      `json:"session_id"`
	Screen     string         `json:"screen,omitzero"`
	Severity   string         `json:"severity"`
	Logger     string         `json:"logger,omitzero"`
	Body       string         `json:"body"`
	Attributes map[string]any `json:"attributes,omitzero"`
	Truncated  bool           `json:"truncated"`
	TraceID    string         `json:"trace_id,omitzero"`
	SpanID     string         `json:"span_id,omitzero"`
	codeColumns
}

func newLogRow(r monitor.Record, s monitor.Session) logRow {
	l := r.Log
	row := logRow{ID: r.ID, OccurredAt: r.Time, SessionID: s.ID, Screen: l.Screen, Severity: l.Severity, Logger: l.Logger,
		Body: l.Body, Attributes: l.Attributes, Truncated: l.Truncated, codeColumns: columnsOf(s)}
	if l.Trace != nil {
		row.TraceID, row.SpanID = l.Trace.TraceID, l.Trace.SpanID
	}
	return row
}

type spanRow struct {
	ID           uuid.UUID      `json:"id"`
	OccurredAt   time.Time      `json:"occurred_at"`
	SessionID    uuid.UUID      `json:"session_id"`
	AppVersion   string         `json:"app_version"`
	AppBuild     string         `json:"app_build"`
	Channel      string         `json:"channel,omitzero"`
	Screen       string         `json:"screen,omitzero"`
	TraceID      string         `json:"trace_id"`
	SpanID       string         `json:"span_id"`
	ParentSpanID string         `json:"parent_span_id,omitzero"`
	Op           string         `json:"op"`
	Description  string         `json:"description"`
	DurationMs   int64          `json:"duration_ms"`
	Status       string         `json:"status"`
	Data         map[string]any `json:"data,omitzero"`
}

func newSpanRow(r monitor.Record, s monitor.Session) spanRow {
	sp := r.Span
	return spanRow{ID: r.ID, OccurredAt: r.Time, SessionID: s.ID, AppVersion: s.Code.AppVersion, AppBuild: s.Code.AppBuild, Channel: s.Channel,
		Screen: sp.Screen, TraceID: sp.TraceID, SpanID: sp.SpanID, ParentSpanID: sp.ParentSpanID, Op: sp.Op, Description: sp.Description,
		DurationMs: *sp.DurationMs, Status: sp.Status, Data: sp.Data}
}

type metricRow struct {
	ID         uuid.UUID         `json:"id"`
	OccurredAt time.Time         `json:"occurred_at"`
	SessionID  uuid.UUID         `json:"session_id"`
	AppVersion string            `json:"app_version"`
	AppBuild   string            `json:"app_build"`
	Channel    string            `json:"channel,omitzero"`
	Name       string            `json:"name"`
	Type       string            `json:"type"`
	Value      float64           `json:"value"`
	Unit       string            `json:"unit"`
	Tags       map[string]string `json:"tags,omitzero"`
}

type profileRow struct {
	ID         uuid.UUID      `json:"id"`
	OccurredAt time.Time      `json:"occurred_at"`
	SessionID  uuid.UUID      `json:"session_id"`
	AppVersion string         `json:"app_version"`
	AppBuild   string         `json:"app_build"`
	Channel    string         `json:"channel,omitzero"`
	TraceID    string         `json:"trace_id"`
	Screen     string         `json:"screen,omitzero"`
	DurationMs int            `json:"duration_ms"`
	Profile    jsontext.Value `json:"profile"`
}

type feedbackRow struct {
	ID         uuid.UUID  `json:"id"`
	OccurredAt time.Time  `json:"occurred_at"`
	SessionID  uuid.UUID  `json:"session_id"`
	AppVersion string     `json:"app_version"`
	AppBuild   string     `json:"app_build"`
	Channel    string     `json:"channel,omitzero"`
	Message    string     `json:"message"`
	Name       string     `json:"name,omitzero"`
	Email      string     `json:"email,omitzero"`
	ErrorID    *uuid.UUID `json:"error_id,omitzero"`
}

type errorRow struct {
	ID         uuid.UUID      `json:"id"`
	OccurredAt time.Time      `json:"occurred_at"`
	SessionID  uuid.UUID      `json:"session_id"`
	Session    jsontext.Value `json:"session"`
	Record     jsontext.Value `json:"record"`
}

// newErrorRow removes what the app's options keep out (tap steps, location
// until that option exists), hashes the user ID, and encodes the error for the inbox.
func (s *Service) newErrorRow(r monitor.Record, sess monitor.Session, org uuid.UUID, taps bool) (errorRow, error) {
	e := r.Error
	e.Location = nil
	if !taps {
		e.Steps = slices.DeleteFunc(e.Steps, func(v jsontext.Value) bool {
			var st struct {
				Type string `json:"type"`
			}
			return json.Unmarshal(v, &st) == nil && st.Type == "tap"
		})
	}
	if e.User != nil {
		e.User = &monitor.User{IDHash: s.keys.UserHash(org, e.User.ID)}
	}
	e.Session, e.Time = nil, r.Time.UnixMilli()
	rec, err := json.Marshal(e, json.Deterministic(true))
	if err != nil {
		return errorRow{}, err
	}
	session, err := json.Marshal(struct {
		ID         uuid.UUID `json:"id"`
		StartedAt  int64     `json:"startedAt"`
		Foreground bool      `json:"foreground"`
		codeColumns
	}{sess.ID, sess.StartedAt.UnixMilli(), *sess.Foreground, columnsOf(sess)}, json.Deterministic(true))
	if err != nil {
		return errorRow{}, err
	}
	return errorRow{ID: r.ID, OccurredAt: r.Time, SessionID: sess.ID, Session: session, Record: rec}, nil
}

type sessionRow struct {
	StartedDay string    `json:"started_day"`
	ID         uuid.UUID `json:"id"`
	StartedAt  time.Time `json:"started_at"`
	Foreground bool      `json:"foreground"`
	Status     string    `json:"status"`
	DurationMs *int64    `json:"duration_ms,omitzero"`
	codeColumns
}

// performanceRows turns the performance issues in a batch's accepted spans into inbox errors (ADR-0050 §4). They are
// derived, so they don't count toward the batch's records or the daily cap.
func (s *Service) performanceRows(b *monitor.Batch, records []monitor.Record, taps bool) ([]errorRow, error) {
	spans := make([]*monitor.Span, len(records))
	for i, r := range records {
		spans[i] = r.Span
	}
	var out []errorRow
	for _, f := range monitor.FindPerformance(spans) {
		r := records[f.Span]
		id, err := uuid.NewV7()
		if err != nil {
			return nil, err
		}
		row, err := s.newErrorRow(monitor.Record{ID: id, Kind: "error", Time: r.Time, Session: r.Session, Error: monitor.PerformanceError(f, r.Span)},
			b.Sessions[r.Session], b.Org, taps)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, nil
}

// sessionKey names one session row.
type sessionKey struct {
	StartedDay string    `json:"started_day"`
	ID         uuid.UUID `json:"id"`
}

// markReleaseHealth marks the sessions that had an error and queues the days
// the batch's sessions started on for the release health recompute (ADR-0049).
func markReleaseHealth(ctx context.Context, q *ingeststore.Queries, org, app uuid.UUID, sessions map[int]*sessionRow, errored map[int]sessionKey) error {
	var days []pgtype.Date
	add := func(day string) {
		t, err := time.Parse(time.DateOnly, day)
		if err == nil && !slices.ContainsFunc(days, func(d pgtype.Date) bool { return d.Time.Equal(t) }) {
			days = append(days, pgtype.Date{Time: t, Valid: true})
		}
	}
	for _, r := range sessions {
		add(r.StartedDay)
	}
	if len(errored) > 0 {
		keys := make([]sessionKey, 0, len(errored))
		for _, k := range errored {
			keys = append(keys, k)
			add(k.StartedDay)
		}
		raw, err := json.Marshal(keys)
		if err != nil {
			return err
		}
		if err := q.MarkSessionsErrored(ctx, ingeststore.MarkSessionsErroredParams{OrgID: org, AppID: app, Sessions: raw}); err != nil {
			return err
		}
	}
	if len(days) == 0 {
		return nil
	}
	slices.SortFunc(days, func(a, b pgtype.Date) int { return a.Time.Compare(b.Time) })
	return q.MarkReleaseDays(ctx, ingeststore.MarkReleaseDaysParams{OrgID: org, AppID: app, Days: days})
}

var statusRank = map[string]int{"started": 0, "ok": 1, "abnormal": 2, "crashed": 3}

// addSession folds a session record into the batch's row for its session: one
// upsert can't touch a row twice, so records of one session merge here first.
func addSession(rows map[int]*sessionRow, r monitor.Record, s monitor.Session) {
	row := rows[r.Session]
	if row == nil {
		row = &sessionRow{StartedDay: s.StartedAt.UTC().Format(time.DateOnly), ID: s.ID, StartedAt: s.StartedAt,
			Foreground: *s.Foreground, Status: r.Status, codeColumns: columnsOf(s)}
		rows[r.Session] = row
	}
	if statusRank[r.Status] > statusRank[row.Status] {
		row.Status = r.Status
	}
	if r.DurationMs >= 0 && (row.DurationMs == nil || r.DurationMs > *row.DurationMs) {
		row.DurationMs = &r.DurationMs
	}
}
