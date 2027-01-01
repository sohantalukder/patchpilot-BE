package tenancy

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// ExploreSpec is one Explore query (ADR-0046).
type ExploreSpec struct {
	// Dataset is errors, logs, spans, metrics or sessions.
	Dataset string `json:"dataset"`
	// Measure is count or installations; spans add avg, p50, p95 and max of the duration, sessions crash_free.
	Measure string `json:"measure"`
	// GroupBy is "" or one of the dataset's group fields, tag:<key> for errors, attr:<key> for logs.
	GroupBy string `json:"groupBy,omitzero"`
	// Query filters the dataset's rows, in the Issues query's syntax with the dataset's keys.
	Query string `json:"query,omitzero"`
	// Days is the period, 1 to 90 (sessions 1 to 8).
	Days int `json:"days"`
}

// ExploreGroup is one group's value over the whole period, with how many rows it holds.
type ExploreGroup struct {
	Group string
	Value float64
	Rows  int64
}

// ExplorePoint is one group's value in one time bucket.
type ExplorePoint struct {
	Group string
	Time  time.Time
	Value float64
}

// ExploreResult is what RunExplore returns: the top 50 groups and the buckets of the top 5.
type ExploreResult struct {
	// Interval is "hour" or "day".
	Interval string
	Groups   []ExploreGroup
	Points   []ExplorePoint
}

// exploreKey is a filter key of a dataset: the field the query reads and, when fixed, its values.
type exploreKey struct {
	field  string
	values []string
}

type exploreDataset struct {
	keys     map[string]exploreKey
	groups   []string
	measures []string
	// open is the prefix an unknown key or group becomes ("tag:" or "attr:"), or "" to refuse it.
	open    string
	text    bool
	maxDays int
}

var (
	platforms       = []string{"android", "ios"}
	exploreDatasets = map[string]exploreDataset{
		"errors": {
			keys: map[string]exploreKey{"release": {field: "app_version"}, "build": {field: "app_build"}, "channel": {field: "channel"},
				"device": {field: "device"}, "os": {field: "os_version"}, "platform": {"platform", platforms}, "type": {field: "type"},
				"level": {"level", []string{"fatal", "error", "warning", "info", "debug"}}, "issue": {field: "issue"}, "country": {field: "country"}},
			groups:   []string{"release", "build", "channel", "device", "os", "platform", "type", "level", "issue", "country"},
			measures: []string{"count", "installations"}, open: "tag:", text: true, maxDays: 90,
		},
		"logs": {
			groups:   []string{"severity", "logger", "release", "build", "channel", "device", "os", "platform", "screen"},
			measures: []string{"count", "installations"}, open: "attr:", text: true, maxDays: 90,
		},
		"spans": {
			keys: map[string]exploreKey{"op": {"op", []string{"ui.load", "ui.action", "http.client", "app.start.cold", "app.start.warm", "custom"}},
				"status": {"status", []string{"ok", "error", "cancelled", "deadline_exceeded"}}, "release": {field: "app_version"}, "build": {field: "app_build"},
				"channel": {field: "channel"}, "device": {field: "device"}, "os": {field: "os_version"}, "platform": {"platform", platforms},
				"screen": {field: "screen"}, "http.method": {field: "http.method"}, "http.status_code": {field: "http.status_code"}, "http.host": {field: "http.host"}},
			groups:   []string{"op", "status", "description", "release", "build", "channel", "device", "os", "platform", "screen", "http.method", "http.status_code", "http.host"},
			measures: []string{"count", "installations", "avg", "p50", "p95", "max"}, text: true, maxDays: 90,
		},
		"metrics": {
			keys: map[string]exploreKey{"name": {field: "name"}, "type": {"type", []string{"counter", "distribution", "gauge"}},
				"unit": {"unit", []string{"none", "ms", "s", "byte", "kb", "mb", "percent", "count"}}, "release": {field: "app_version"},
				"build": {field: "app_build"}, "channel": {field: "channel"}, "device": {field: "device"}, "os": {field: "os_version"},
				"platform": {"platform", platforms}},
			groups:   []string{"name", "type", "unit", "release", "build", "channel", "device", "os", "platform"},
			measures: []string{"count", "installations", "sum", "avg", "min", "max", "p50", "p95", "last"}, open: "tag:", text: true, maxDays: 90,
		},
		"sessions": {
			keys: map[string]exploreKey{"status": {"status", []string{"started", "ok", "abnormal", "crashed"}}, "release": {field: "app_version"},
				"build": {field: "app_build"}, "channel": {field: "channel"}, "platform": {"platform", platforms}},
			groups:   []string{"status", "release", "build", "channel", "platform"},
			measures: []string{"count", "installations", "crash_free"}, maxDays: 8,
		},
	}
)

// checkExplore refuses a spec RunExplore can't run and returns its filter terms.
func checkExplore(spec ExploreSpec) ([]queryTerm, error) {
	ds, ok := exploreDatasets[spec.Dataset]
	switch {
	case !ok:
		return nil, fmt.Errorf("%w: the dataset is errors, logs, spans, metrics or sessions", ErrInvalidArgument)
	case !slices.Contains(ds.measures, spec.Measure):
		return nil, fmt.Errorf("%w: %s can show %s", ErrInvalidArgument, spec.Dataset, strings.Join(ds.measures, ", "))
	case spec.Days < 1 || spec.Days > ds.maxDays:
		return nil, fmt.Errorf("%w: %s go back 1 to %d days", ErrInvalidArgument, spec.Dataset, ds.maxDays)
	}
	if g := spec.GroupBy; g != "" && !slices.Contains(ds.groups, g) {
		key, isOpen := strings.CutPrefix(g, ds.open)
		if ds.open == "" || !isOpen || !queryKeyPattern.MatchString(key) {
			return nil, fmt.Errorf("%w: %s group by %s", ErrInvalidArgument, spec.Dataset, strings.Join(ds.groups, ", "))
		}
	}
	if spec.Dataset == "logs" {
		return parseLogQuery(spec.Query)
	}
	return parseExploreQuery(ds, spec.Dataset, spec.Query)
}

// parseExploreQuery reads a filter for errors, spans or sessions: the Issues query's syntax with the dataset's keys.
func parseExploreQuery(ds exploreDataset, name, query string) ([]queryTerm, error) {
	if !utf8.ValidString(query) || utf8.RuneCountInString(query) > maxQueryLen {
		return nil, fmt.Errorf("%w: a query is at most %d characters", ErrInvalidArgument, maxQueryLen)
	}
	tokens, err := queryTokens(query)
	if err != nil {
		return nil, err
	}
	if len(tokens) > maxQueryTerms {
		return nil, fmt.Errorf("%w: a query has at most %d terms", ErrInvalidArgument, maxQueryTerms)
	}
	var out []queryTerm
	var words []string
	for _, t := range tokens {
		if t.key == "" {
			if !ds.text {
				return nil, fmt.Errorf("%w: %s take no free text; use a key, like status:crashed", ErrInvalidArgument, name)
			}
			if !t.quoted && !t.not {
				words = append(words, t.value)
				continue
			}
			p, err := paging.Pattern(t.value)
			if err != nil || p == "" {
				return nil, fmt.Errorf("%w: search text is 1 to %d characters", ErrInvalidArgument, paging.MaxSearch)
			}
			out = append(out, queryTerm{Field: "text", Value: p, Not: t.not})
			continue
		}
		bad := func(want string) error {
			return fmt.Errorf("%w: in %s:%s, %s", ErrInvalidArgument, t.key, t.value, want)
		}
		k, known := ds.keys[t.key]
		switch {
		case t.value == "":
			return nil, bad("add a value after the colon")
		case utf8.RuneCountInString(t.value) > 200:
			return nil, bad("at most 200 characters")
		case known && k.values != nil && !slices.Contains(k.values, t.value):
			return nil, bad("use " + strings.Join(k.values, ", "))
		case known:
			out = append(out, queryTerm{Field: k.field, Value: strings.TrimPrefix(t.value, "#"), Not: t.not})
		case ds.open != "":
			out = append(out, queryTerm{Field: ds.open + t.key, Value: t.value, Not: t.not})
		default:
			keys := make([]string, 0, len(ds.keys))
			for key := range ds.keys {
				keys = append(keys, key)
			}
			slices.Sort(keys)
			return nil, bad(name + " filter by " + strings.Join(keys, ", "))
		}
	}
	if len(words) > 0 {
		p, err := paging.Pattern(strings.Join(words, " "))
		if err != nil {
			return nil, fmt.Errorf("%w: search text is 1 to %d characters", ErrInvalidArgument, paging.MaxSearch)
		}
		out = append(out, queryTerm{Field: "text", Value: p})
	}
	return out, nil
}

// exploreRow is a row as every Explore query returns it.
type exploreRow = tenantstore.ExploreErrorsRow

// RunExplore runs one Explore query over an app's records (ADR-0046): the top
// 50 groups by value over the period, and the value per hour (periods up to 2
// days) or UTC day for the top 5. A run is cut off after 5 seconds.
func (s *Service) RunExplore(ctx context.Context, a Actor, orgID, appID uuid.UUID, spec ExploreSpec) (ExploreResult, error) {
	terms, err := checkExplore(spec)
	if err != nil {
		return ExploreResult{}, err
	}
	since, _ := issueSince(spec.Days)
	out := ExploreResult{Interval: "day"}
	if spec.Days <= 2 {
		out.Interval = "hour"
	}
	err = s.as(ctx, a, orgID, needMonitoringRead, "monitoring.explore", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		if err := q.ExploreTimeout(ctx); err != nil {
			return fmt.Errorf("explore timeout: %w", err)
		}
		at := pgtype.Timestamptz{Time: since, Valid: true}
		raw := termsJSON(terms)
		var rows []exploreRow
		var err error
		switch spec.Dataset {
		case "errors":
			rows, err = q.ExploreErrors(ctx, tenantstore.ExploreErrorsParams{OrgID: orgID, AppID: appID, Since: at, GroupBy: spec.GroupBy, Bucket: out.Interval, Terms: raw, Measure: spec.Measure})
		case "logs":
			var r []tenantstore.ExploreLogsRow
			r, err = q.ExploreLogs(ctx, tenantstore.ExploreLogsParams{OrgID: orgID, AppID: appID, Since: at, GroupBy: spec.GroupBy, Bucket: out.Interval, Terms: raw, Measure: spec.Measure})
			rows = convertRows(r, func(x tenantstore.ExploreLogsRow) exploreRow { return exploreRow(x) })
		case "spans":
			var r []tenantstore.ExploreSpansRow
			r, err = q.ExploreSpans(ctx, tenantstore.ExploreSpansParams{OrgID: orgID, AppID: appID, Since: at, GroupBy: spec.GroupBy, Bucket: out.Interval, Terms: raw, Measure: spec.Measure})
			rows = convertRows(r, func(x tenantstore.ExploreSpansRow) exploreRow { return exploreRow(x) })
		case "metrics":
			var r []tenantstore.ExploreMetricsRow
			r, err = q.ExploreMetrics(ctx, tenantstore.ExploreMetricsParams{OrgID: orgID, AppID: appID, Since: at, GroupBy: spec.GroupBy, Bucket: out.Interval, Terms: raw, Measure: spec.Measure})
			rows = convertRows(r, func(x tenantstore.ExploreMetricsRow) exploreRow { return exploreRow(x) })
		case "sessions":
			var r []tenantstore.ExploreSessionsRow
			r, err = q.ExploreSessions(ctx, tenantstore.ExploreSessionsParams{OrgID: orgID, AppID: appID, Since: at, GroupBy: spec.GroupBy, Bucket: out.Interval, Terms: raw, Measure: spec.Measure})
			rows = convertRows(r, func(x tenantstore.ExploreSessionsRow) exploreRow { return exploreRow(x) })
		}
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "57014" {
			return fmt.Errorf("%w: this query took too long; narrow the period or add filters", ErrInvalidArgument)
		}
		if err != nil {
			return fmt.Errorf("explore %s: %w", spec.Dataset, err)
		}
		for _, r := range rows {
			if r.Kind == "total" {
				out.Groups = append(out.Groups, ExploreGroup{Group: r.Grp, Value: r.Value, Rows: r.N})
			} else {
				out.Points = append(out.Points, ExplorePoint{Group: r.Grp, Time: r.Bucket.Time.UTC(), Value: r.Value})
			}
		}
		return nil
	})
	return out, err
}

func convertRows[T any](in []T, f func(T) exploreRow) []exploreRow {
	out := make([]exploreRow, len(in))
	for i, x := range in {
		out[i] = f(x)
	}
	return out
}

// SavedExplore is a member's saved Explore query.
type SavedExplore struct {
	ID        uuid.UUID
	Name      string
	Spec      ExploreSpec
	CreatedAt time.Time
}

// ListExploreQueries returns the caller's saved Explore queries for an app, oldest first.
func (s *Service) ListExploreQueries(ctx context.Context, a Actor, orgID, appID uuid.UUID) ([]SavedExplore, error) {
	var out []SavedExplore
	err := s.as(ctx, a, orgID, needMonitoringRead, "monitoring.explore_queries", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.ListExploreQueries(ctx, tenantstore.ListExploreQueriesParams{OrgID: orgID, AppID: appID, IdentityID: m.identityID})
		if err != nil {
			return fmt.Errorf("explore queries: %w", err)
		}
		for _, r := range rows {
			var spec ExploreSpec
			if err := json.Unmarshal(r.Spec, &spec); err != nil {
				return fmt.Errorf("explore query %s: %w", r.ID, err)
			}
			out = append(out, SavedExplore{ID: r.ID, Name: r.Name, Spec: spec, CreatedAt: r.CreatedAt.Time})
		}
		return nil
	})
	return out, err
}

// SaveExploreQuery keeps a named Explore query for the caller; at most 20 per app. It is checked as RunExplore would check it.
func (s *Service) SaveExploreQuery(ctx context.Context, a Actor, orgID, appID uuid.UUID, name string, spec ExploreSpec) (SavedExplore, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 64 {
		return SavedExplore{}, fmt.Errorf("%w: a name is 1 to 64 characters", ErrInvalidArgument)
	}
	if _, err := checkExplore(spec); err != nil {
		return SavedExplore{}, err
	}
	raw, err := json.Marshal(spec)
	if err != nil {
		return SavedExplore{}, err
	}
	var out SavedExplore
	err = s.as(ctx, a, orgID, needMonitoringRead, "monitoring.explore_query_add", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		n, err := q.CountExploreQueries(ctx, tenantstore.CountExploreQueriesParams{OrgID: orgID, AppID: appID, IdentityID: m.identityID})
		if err != nil {
			return err
		}
		if n >= maxSavedSearches {
			return fmt.Errorf("%w: you keep at most %d saved queries per app", ErrConflict, maxSavedSearches)
		}
		row, err := q.AddExploreQuery(ctx, tenantstore.AddExploreQueryParams{OrgID: orgID, AppID: appID, IdentityID: m.identityID, Name: name, Spec: raw})
		if err != nil {
			return fmt.Errorf("save explore query: %w", err)
		}
		out = SavedExplore{ID: row.ID, Name: name, Spec: spec, CreatedAt: row.CreatedAt.Time}
		return nil
	})
	return out, err
}

// DeleteExploreQuery deletes one of the caller's saved Explore queries.
func (s *Service) DeleteExploreQuery(ctx context.Context, a Actor, orgID, appID, id uuid.UUID) error {
	return s.as(ctx, a, orgID, needMonitoringRead, "monitoring.explore_query_delete", func(q *tenantstore.Queries, m member) error {
		n, err := q.DeleteExploreQuery(ctx, tenantstore.DeleteExploreQueryParams{OrgID: orgID, AppID: appID, ID: id, IdentityID: m.identityID})
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("%w: no saved query of yours with this ID", ErrNotFound)
		}
		return nil
	})
}

// MetricName is a custom metric an app sent, with when it was last seen.
type MetricName struct {
	Name, Type, Unit string
	LastSeen         time.Time
}

// ListMetricNames returns the custom metrics an app sent in the last 30 days, newest first, at most 200 (ADR-0053).
func (s *Service) ListMetricNames(ctx context.Context, a Actor, orgID, appID uuid.UUID) ([]MetricName, error) {
	var out []MetricName
	err := s.as(ctx, a, orgID, needMonitoringRead, "monitoring.metric_names", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.MetricNames(ctx, tenantstore.MetricNamesParams{OrgID: orgID, AppID: appID})
		if err != nil {
			return fmt.Errorf("metric names: %w", err)
		}
		for _, r := range rows {
			out = append(out, MetricName{Name: r.Name, Type: r.Type, Unit: r.Unit, LastSeen: r.LastSeen.Time})
		}
		return nil
	})
	return out, err
}
