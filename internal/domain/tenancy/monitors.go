package tenancy

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// Limits on monitors (ADR-0048).
const (
	maxMonitors       = 50
	maxMonitorTargets = 20
	maxSlackChannels  = 50
	defaultQuiet      = 30
)

var (
	monitorDatasets  = []string{"sessions", "spans", "logs", "metrics"}
	slackHookPattern = regexp.MustCompile(`^https://hooks\.slack\.com/services/[A-Za-z0-9_/-]{10,300}$`)
)

// MonitorInput is what a member sets on a monitor. Kind issue takes Issue, kind metric takes Metric.
type MonitorInput struct {
	Name   string
	Kind   string
	Issue  *monitor.IssueAlert
	Metric *monitor.MetricAlert
	// EmailTo, WebhookIDs and SlackIDs are who hears about a firing: 20 in all.
	EmailTo, WebhookIDs, SlackIDs []uuid.UUID
	// PauseDeployments is the release guardrail, for number monitors.
	PauseDeployments bool
	// QuietMinutes is 5 to 10080; 0 means 30.
	QuietMinutes int
	Muted        bool
}

// Monitor is an app's alert rule.
type Monitor struct {
	MonitorInput
	ID          uuid.UUID
	Level       string
	LevelSince  time.Time
	LastFiredAt time.Time
	Version     int
	UpdatedAt   time.Time
	UpdatedBy   string
}

// PausedDeployment is a deployment the release guardrail paused.
type PausedDeployment struct {
	ID       uuid.UUID `json:"id"`
	Channel  string    `json:"channel"`
	Platform string    `json:"platform"`
	Update   int       `json:"update,omitzero"`
}

// MonitorFiring is one entry of a monitor's history.
type MonitorFiring struct {
	ID          uuid.UUID
	MonitorID   uuid.UUID
	MonitorName string
	Kind        string
	// Level is fired (an issue monitor), warning, critical or resolved.
	Level string
	// Reason is new, regressed, escalating, frequency, users or threshold.
	Reason      string
	Value       *float64
	IssueNumber int
	IssueType   string
	Sent        int
	Quiet       bool
	Paused      []PausedDeployment
	CreatedAt   time.Time
}

// MonitorTarget is someone or somewhere a monitor can send to.
type MonitorTarget struct {
	ID   uuid.UUID
	Name string
}

// MonitorTargets are the members who may read monitoring, the webhook endpoints (by host) and the Slack channels.
type MonitorTargets struct {
	Members, Webhooks, Slack []MonitorTarget
}

// SlackChannel is an organization's Slack incoming webhook; its URL is never returned.
type SlackChannel struct {
	ID        uuid.UUID
	Name      string
	CreatedAt time.Time
}

// checkMonitor refuses a monitor its kind can't hold, fills defaults and
// compiles a number monitor's filter, and returns the spec as stored.
func checkMonitor(in *MonitorInput) ([]byte, error) {
	bad := func(why string) error { return fmt.Errorf("%w: %s", ErrInvalidArgument, why) }
	in.Name = strings.TrimSpace(in.Name)
	if n := utf8.RuneCountInString(in.Name); n < 1 || n > 64 {
		return nil, bad("a name is 1 to 64 characters")
	}
	if in.QuietMinutes == 0 {
		in.QuietMinutes = defaultQuiet
	}
	if in.QuietMinutes < 5 || in.QuietMinutes > 10080 {
		return nil, bad("the quiet period is 5 minutes to 7 days")
	}
	in.EmailTo, in.WebhookIDs, in.SlackIDs = uniqueIDs(in.EmailTo), uniqueIDs(in.WebhookIDs), uniqueIDs(in.SlackIDs)
	if len(in.EmailTo)+len(in.WebhookIDs)+len(in.SlackIDs) > maxMonitorTargets {
		return nil, bad(fmt.Sprintf("a monitor sends to at most %d members, endpoints and channels", maxMonitorTargets))
	}
	switch in.Kind {
	case monitor.KindIssue:
		if in.Issue == nil || in.Metric != nil {
			return nil, bad("an issue monitor takes issue triggers")
		}
		if in.PauseDeployments {
			return nil, bad("only number monitors pause deployments")
		}
		if err := checkIssueAlert(in.Issue); err != nil {
			return nil, err
		}
		return json.Marshal(in.Issue)
	case monitor.KindMetric:
		if in.Metric == nil || in.Issue != nil {
			return nil, bad("a number monitor takes a measure and levels")
		}
		if err := checkMetricAlert(in.Metric); err != nil {
			return nil, err
		}
		return json.Marshal(in.Metric)
	}
	return nil, bad("the kind is issue or metric")
}

func checkIssueAlert(a *monitor.IssueAlert) error {
	bad := func(why string) error { return fmt.Errorf("%w: %s", ErrInvalidArgument, why) }
	var triggers []string
	for _, t := range monitor.IssueTriggers {
		if slices.Contains(a.Triggers, t) {
			triggers = append(triggers, t)
		}
	}
	if len(triggers) == 0 || len(triggers) != len(uniqueStrings(a.Triggers)) {
		return bad("choose triggers from " + strings.Join(monitor.IssueTriggers, ", "))
	}
	a.Triggers = triggers
	if slices.Contains(triggers, "frequency") {
		if a.EventCount < 1 || a.EventCount > 1_000_000 || a.EventHours < 1 || a.EventHours > 168 {
			return bad("seen N times is 1 to 1,000,000 times in 1 to 168 hours")
		}
	} else {
		a.EventCount, a.EventHours = 0, 0
	}
	if slices.Contains(triggers, "users") {
		if a.UserCount < 1 || a.UserCount > 1_000_000 || a.UserDays < 1 || a.UserDays > 30 {
			return bad("affects N installations is 1 to 1,000,000 installations in 1 to 30 days")
		}
	} else {
		a.UserCount, a.UserDays = 0, 0
	}
	a.Priorities = uniqueStrings(a.Priorities)
	for _, p := range a.Priorities {
		if !slices.Contains(issuePriorities, p) {
			return bad("priorities are high, medium and low")
		}
	}
	if a.Platform != "" && !slices.Contains(platforms, a.Platform) {
		return bad("the platform is android or ios")
	}
	return nil
}

func checkMetricAlert(a *monitor.MetricAlert) error {
	bad := func(why string) error { return fmt.Errorf("%w: %s", ErrInvalidArgument, why) }
	if !slices.Contains(monitorDatasets, a.Dataset) {
		return bad("number monitors watch sessions, spans or logs; alert on errors with an issue monitor")
	}
	terms, err := checkExplore(ExploreSpec{Dataset: a.Dataset, Measure: a.Measure, Query: a.Query, Days: 1})
	if err != nil {
		return err
	}
	if a.WindowMinutes < 5 || a.WindowMinutes > 1440 {
		return bad("the window is 5 minutes to 24 hours")
	}
	if a.MinRows == 0 {
		a.MinRows = 1
	}
	if a.MinRows < 1 || a.MinRows > 1_000_000 {
		return bad("the minimum sample is 1 to 1,000,000")
	}
	// worse reports whether x is further into alert than y.
	worse := func(x, y float64) bool { return a.Above && x > y || !a.Above && x < y }
	for _, v := range []*float64{&a.Critical, a.Warning, a.Resolve} {
		if v != nil && (math.IsNaN(*v) || math.IsInf(*v, 0)) {
			return bad("levels are numbers")
		}
	}
	if a.Warning != nil && !worse(a.Critical, *a.Warning) {
		return bad("the warning level comes before the critical level")
	}
	if a.Resolve != nil {
		first := a.Critical
		if a.Warning != nil {
			first = *a.Warning
		}
		if worse(*a.Resolve, first) {
			return bad("the resolve level is at or past the first alert level, on the healthy side")
		}
	}
	a.Terms, a.Channel, a.Platform = termsJSON(terms), "", ""
	for _, t := range terms {
		switch {
		case t.Not:
		case t.Field == "channel":
			a.Channel = t.Value
		case t.Field == "platform":
			a.Platform = t.Value
		}
	}
	return nil
}

func uniqueIDs(in []uuid.UUID) []uuid.UUID {
	out := []uuid.UUID{}
	for _, id := range in {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

func uniqueStrings(in []string) []string {
	var out []string
	for _, s := range in {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// checkTargets refuses a member who can't read monitoring, or an endpoint or channel the organization doesn't have.
func checkTargets(ctx context.Context, q *tenantstore.Queries, orgID uuid.UUID, in MonitorInput) error {
	t, err := monitorTargets(ctx, q, orgID)
	if err != nil {
		return err
	}
	for _, c := range []struct {
		ids  []uuid.UUID
		have []MonitorTarget
		what string
	}{{in.EmailTo, t.Members, "a member who can see monitoring"}, {in.WebhookIDs, t.Webhooks, "a webhook endpoint"}, {in.SlackIDs, t.Slack, "a Slack channel"}} {
		for _, id := range c.ids {
			if !slices.ContainsFunc(c.have, func(x MonitorTarget) bool { return x.ID == id }) {
				return fmt.Errorf("%w: %s is not %s of this organization", ErrInvalidArgument, id, c.what)
			}
		}
	}
	return nil
}

func monitorTargets(ctx context.Context, q *tenantstore.Queries, orgID uuid.UUID) (MonitorTargets, error) {
	var out MonitorTargets
	members, err := q.MonitorMembers(ctx, orgID)
	if err != nil {
		return out, fmt.Errorf("monitor members: %w", err)
	}
	for _, m := range members {
		if authz.Role(m.Role).Can(authz.MonitoringRead) {
			out.Members = append(out.Members, MonitorTarget{ID: m.IdentityID, Name: m.Name})
		}
	}
	hooks, err := q.MonitorWebhookEndpoints(ctx, orgID)
	if err != nil {
		return out, fmt.Errorf("monitor webhooks: %w", err)
	}
	for _, h := range hooks {
		name := h.Url
		if u, err := url.Parse(h.Url); err == nil {
			name = u.Host
		}
		out.Webhooks = append(out.Webhooks, MonitorTarget{ID: h.ID, Name: name})
	}
	slack, err := q.ListSlackChannels(ctx, orgID)
	if err != nil {
		return out, fmt.Errorf("slack channels: %w", err)
	}
	for _, c := range slack {
		out.Slack = append(out.Slack, MonitorTarget{ID: c.ID, Name: c.Name})
	}
	return out, nil
}

// monitorFromRow turns a stored monitor into a Monitor.
func monitorFromRow(r tenantstore.GetMonitorRow) (Monitor, error) {
	m := Monitor{MonitorInput: MonitorInput{Name: r.Name, Kind: r.Kind, EmailTo: r.EmailTo, WebhookIDs: r.WebhookIds, SlackIDs: r.SlackIds,
		PauseDeployments: r.PauseDeployments, QuietMinutes: int(r.QuietMinutes), Muted: r.Muted},
		ID: r.ID, Level: r.Level, LevelSince: r.LevelSince.Time, LastFiredAt: r.LastFiredAt.Time, Version: int(r.Version),
		UpdatedAt: r.UpdatedAt.Time, UpdatedBy: r.UpdatedByName}
	var err error
	if r.Kind == monitor.KindIssue {
		m.Issue = &monitor.IssueAlert{}
		err = json.Unmarshal(r.Spec, m.Issue)
	} else {
		m.Metric = &monitor.MetricAlert{}
		err = json.Unmarshal(r.Spec, m.Metric)
	}
	if err != nil {
		return Monitor{}, fmt.Errorf("monitor %s: %w", r.ID, err)
	}
	return m, nil
}

// ListMonitors returns an app's monitors by name.
func (s *Service) ListMonitors(ctx context.Context, a Actor, orgID, appID uuid.UUID) ([]Monitor, error) {
	var out []Monitor
	err := s.as(ctx, a, orgID, needMonitoringRead, "monitor.list", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.ListMonitors(ctx, tenantstore.ListMonitorsParams{OrgID: orgID, AppID: appID})
		if err != nil {
			return fmt.Errorf("monitors: %w", err)
		}
		for _, r := range rows {
			m, err := monitorFromRow(tenantstore.GetMonitorRow(r))
			if err != nil {
				return err
			}
			out = append(out, m)
		}
		return nil
	})
	return out, err
}

// GetMonitor returns one monitor.
func (s *Service) GetMonitor(ctx context.Context, a Actor, orgID, appID, id uuid.UUID) (Monitor, error) {
	var out Monitor
	err := s.as(ctx, a, orgID, needMonitoringRead, "monitor.get", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		r, err := q.GetMonitor(ctx, tenantstore.GetMonitorParams{OrgID: orgID, AppID: appID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: monitor", ErrNotFound)
		}
		if err != nil {
			return fmt.Errorf("monitor: %w", err)
		}
		out, err = monitorFromRow(r)
		return err
	})
	return out, err
}

// CreateMonitor adds a monitor. Members with issues.manage; audited; at most 50 per app.
func (s *Service) CreateMonitor(ctx context.Context, a Actor, orgID, appID uuid.UUID, in MonitorInput) (Monitor, error) {
	spec, err := checkMonitor(&in)
	if err != nil {
		return Monitor{}, err
	}
	var out Monitor
	err = s.as(ctx, a, orgID, needIssuesManage, "monitor.create", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		if err := checkTargets(ctx, q, orgID, in); err != nil {
			return err
		}
		n, err := q.CountMonitors(ctx, tenantstore.CountMonitorsParams{OrgID: orgID, AppID: appID})
		if err != nil {
			return err
		}
		if n >= maxMonitors {
			return fmt.Errorf("%w: an app keeps at most %d monitors", ErrConflict, maxMonitors)
		}
		row, err := q.AddMonitor(ctx, tenantstore.AddMonitorParams{OrgID: orgID, AppID: appID, Name: in.Name, Kind: in.Kind, Spec: spec,
			EmailTo: in.EmailTo, WebhookIds: in.WebhookIDs, SlackIds: in.SlackIDs, PauseDeployments: in.PauseDeployments,
			QuietMinutes: int32(in.QuietMinutes), Muted: in.Muted, Actor: uuid.NullUUID{UUID: m.identityID, Valid: m.identityID != uuid.Nil}})
		if err != nil {
			return fmt.Errorf("add monitor: %w", err)
		}
		out = Monitor{MonitorInput: in, ID: row.ID, Level: row.Level, LevelSince: row.LevelSince.Time, Version: int(row.Version), UpdatedAt: row.UpdatedAt.Time}
		return audit(ctx, q, m, "monitor.create", "success", "app", appID)
	})
	return out, err
}

// UpdateMonitor saves a monitor if it is still at version; otherwise it is refused as a conflict. Its kind can't
// change. Members with issues.manage; audited.
func (s *Service) UpdateMonitor(ctx context.Context, a Actor, orgID, appID, id uuid.UUID, version int, in MonitorInput) (Monitor, error) {
	spec, err := checkMonitor(&in)
	if err != nil {
		return Monitor{}, err
	}
	var out Monitor
	err = s.as(ctx, a, orgID, needIssuesManage, "monitor.update", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		if err := checkTargets(ctx, q, orgID, in); err != nil {
			return err
		}
		row, err := q.UpdateMonitor(ctx, tenantstore.UpdateMonitorParams{OrgID: orgID, AppID: appID, ID: id, Version: int32(version), Kind: in.Kind,
			Name: in.Name, Spec: spec, EmailTo: in.EmailTo, WebhookIds: in.WebhookIDs, SlackIds: in.SlackIDs, PauseDeployments: in.PauseDeployments,
			QuietMinutes: int32(in.QuietMinutes), Muted: in.Muted, Actor: uuid.NullUUID{UUID: m.identityID, Valid: m.identityID != uuid.Nil}})
		if errors.Is(err, pgx.ErrNoRows) {
			cur, gerr := q.GetMonitor(ctx, tenantstore.GetMonitorParams{OrgID: orgID, AppID: appID, ID: id})
			switch {
			case errors.Is(gerr, pgx.ErrNoRows):
				return fmt.Errorf("%w: monitor", ErrNotFound)
			case gerr == nil && cur.Kind != in.Kind:
				return fmt.Errorf("%w: a monitor's kind can't change; create a new one", ErrInvalidArgument)
			}
			return fmt.Errorf("%w: someone saved this monitor since you opened it; reload to see their changes", ErrConflict)
		}
		if err != nil {
			return fmt.Errorf("update monitor: %w", err)
		}
		out = Monitor{MonitorInput: in, ID: id, Level: row.Level, LevelSince: row.LevelSince.Time, Version: int(row.Version), UpdatedAt: row.UpdatedAt.Time}
		return audit(ctx, q, m, "monitor.update", "success", "app", appID)
	})
	return out, err
}

// DeleteMonitor deletes a monitor and its history. Members with issues.manage; audited.
func (s *Service) DeleteMonitor(ctx context.Context, a Actor, orgID, appID, id uuid.UUID) error {
	return s.as(ctx, a, orgID, needIssuesManage, "monitor.delete", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		n, err := q.DeleteMonitor(ctx, tenantstore.DeleteMonitorParams{OrgID: orgID, AppID: appID, ID: id})
		if err != nil {
			return fmt.Errorf("delete monitor: %w", err)
		}
		if n == 0 {
			return fmt.Errorf("%w: monitor", ErrNotFound)
		}
		return audit(ctx, q, m, "monitor.delete", "success", "app", appID)
	})
}

// ListMonitorFirings pages an app's firings, newest first: every monitor's, or one's when monitorID is set.
func (s *Service) ListMonitorFirings(ctx context.Context, a Actor, orgID, appID, monitorID uuid.UUID, p paging.Request) ([]MonitorFiring, string, error) {
	bt, bid, err := paging.TimeArgs(p.Token)
	limit, _, err := checkPage(p, 200, err)
	if err != nil {
		return nil, "", err
	}
	var out []MonitorFiring
	var next string
	err = s.as(ctx, a, orgID, needMonitoringRead, "monitor.firings", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.ListMonitorFirings(ctx, tenantstore.ListMonitorFiringsParams{OrgID: orgID, AppID: appID,
			MonitorID: uuid.NullUUID{UUID: monitorID, Valid: monitorID != uuid.Nil}, BeforeTime: bt, BeforeID: bid, MaxRows: limit + 1})
		if err != nil {
			return fmt.Errorf("monitor firings: %w", err)
		}
		rows, next = paging.Trim(rows, limit, func(r tenantstore.ListMonitorFiringsRow) string { return paging.TimeToken(r.CreatedAt.Time, r.ID) })
		for _, r := range rows {
			f := MonitorFiring{ID: r.ID, MonitorID: r.MonitorID, MonitorName: r.MonitorName, Kind: r.Kind, Level: r.Level, Reason: r.Reason,
				IssueNumber: int(r.IssueNumber.Int32), IssueType: r.IssueType.String, Sent: int(r.Sent), Quiet: r.Quiet, CreatedAt: r.CreatedAt.Time}
			if r.Value.Valid {
				f.Value = &r.Value.Float64
			}
			if err := json.Unmarshal(r.Paused, &f.Paused); err != nil {
				return fmt.Errorf("firing %s: %w", r.ID, err)
			}
			out = append(out, f)
		}
		return nil
	})
	return out, next, err
}

// GetMonitorTargets returns who and where the organization's monitors can send to.
func (s *Service) GetMonitorTargets(ctx context.Context, a Actor, orgID uuid.UUID) (MonitorTargets, error) {
	var out MonitorTargets
	err := s.as(ctx, a, orgID, needMonitoringRead, "monitor.targets", func(q *tenantstore.Queries, _ member) error {
		var err error
		out, err = monitorTargets(ctx, q, orgID)
		return err
	})
	return out, err
}

// ListSlackChannels returns the organization's Slack channels by name. Owners and admins.
func (s *Service) ListSlackChannels(ctx context.Context, identityID, orgID uuid.UUID) ([]SlackChannel, error) {
	var out []SlackChannel
	err := s.withMember(ctx, identityID, orgID, authz.WebhooksManage, "slack.list", func(q *tenantstore.Queries, _ member) error {
		rows, err := q.ListSlackChannels(ctx, orgID)
		if err != nil {
			return fmt.Errorf("slack channels: %w", err)
		}
		for _, r := range rows {
			out = append(out, SlackChannel{ID: r.ID, Name: r.Name, CreatedAt: r.CreatedAt.Time})
		}
		return nil
	})
	return out, err
}

// CreateSlackChannel keeps a Slack incoming-webhook URL, sealed, under a name. Owners and admins; audited; at most 50.
func (s *Service) CreateSlackChannel(ctx context.Context, identityID, orgID uuid.UUID, name, hookURL string) (SlackChannel, error) {
	if s.hookSecrets == nil {
		return SlackChannel{}, ErrWebhooksOff
	}
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 80 {
		return SlackChannel{}, fmt.Errorf("%w: a name is 1 to 80 characters", ErrInvalidArgument)
	}
	hookURL = strings.TrimSpace(hookURL)
	if !slackHookPattern.MatchString(hookURL) {
		return SlackChannel{}, fmt.Errorf("%w: paste the channel's incoming-webhook URL; it starts with https://hooks.slack.com/services/", ErrInvalidArgument)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return SlackChannel{}, err
	}
	out := SlackChannel{ID: id, Name: name}
	err = s.withMember(ctx, identityID, orgID, authz.WebhooksManage, "slack.create", func(q *tenantstore.Queries, m member) error {
		n, err := q.CountSlackChannels(ctx, orgID)
		if err != nil {
			return err
		}
		if n >= maxSlackChannels {
			return fmt.Errorf("%w: an organization can have %d Slack channels", ErrQuotaExceeded, maxSlackChannels)
		}
		at, err := q.AddSlackChannel(ctx, tenantstore.AddSlackChannelParams{OrgID: orgID, ID: id, Name: name,
			UrlSealed: s.hookSecrets.Seal([]byte(hookURL), id), CreatedBy: identityID})
		if err != nil {
			return fmt.Errorf("add slack channel: %w", err)
		}
		out.CreatedAt = at.Time
		return audit(ctx, q, m, "slack.create", "success", "slack_channel", id)
	})
	return out, err
}

// DeleteSlackChannel deletes a Slack channel; monitors that named it stop sending there. Owners and admins; audited.
func (s *Service) DeleteSlackChannel(ctx context.Context, identityID, orgID, id uuid.UUID) error {
	return s.withMember(ctx, identityID, orgID, authz.WebhooksManage, "slack.delete", func(q *tenantstore.Queries, m member) error {
		n, err := q.DeleteSlackChannel(ctx, tenantstore.DeleteSlackChannelParams{OrgID: orgID, ID: id})
		if err != nil {
			return fmt.Errorf("delete slack channel: %w", err)
		}
		if n == 0 {
			return fmt.Errorf("%w: Slack channel", ErrNotFound)
		}
		return audit(ctx, q, m, "slack.delete", "success", "slack_channel", id)
	})
}
