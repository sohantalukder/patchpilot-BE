package tenancy

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// Limits on dashboards (ADR-0047).
const (
	maxDashboards    = 50
	maxWidgets       = 24
	maxWidgetsJSON   = 16384
	dashboardDefault = 7
)

var (
	widgetKinds     = []string{"number", "line", "bar", "table"}
	widgetWidths    = []int{1, 2, 4}
	widgetIDPattern = regexp.MustCompile(`^[a-z0-9]{1,16}$`)
)

// Widget is one panel of a dashboard: an Explore query without a period, drawn as Kind.
type Widget struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Kind is number, line, bar or table.
	Kind string `json:"kind"`
	// Width is 1, 2 or 4 of the dashboard's 4 columns.
	Width   int    `json:"width"`
	Dataset string `json:"dataset"`
	Measure string `json:"measure"`
	GroupBy string `json:"groupBy,omitzero"`
	Query   string `json:"query,omitzero"`
}

// Dashboard is an app's dashboard.
type Dashboard struct {
	ID          uuid.UUID
	Name        string
	Days        int
	Widgets     []Widget
	WidgetCount int
	Version     int
	UpdatedAt   time.Time
	UpdatedBy   string
}

// dashboardTemplates are the dashboards a member can start from.
var dashboardTemplates = map[string]struct {
	name    string
	widgets []Widget
}{
	"session-health": {"Mobile session health", []Widget{
		{ID: "crashfree", Title: "Crash-free sessions", Kind: "number", Width: 1, Dataset: "sessions", Measure: "crash_free"},
		{ID: "sessions", Title: "Sessions", Kind: "number", Width: 1, Dataset: "sessions", Measure: "count"},
		{ID: "users", Title: "Installations with sessions", Kind: "number", Width: 1, Dataset: "sessions", Measure: "installations"},
		{ID: "errors", Title: "Errors", Kind: "number", Width: 1, Dataset: "errors", Measure: "count"},
		{ID: "byrelease", Title: "Sessions by release", Kind: "line", Width: 2, Dataset: "sessions", Measure: "count", GroupBy: "release"},
		{ID: "crashrelease", Title: "Crash-free by release", Kind: "bar", Width: 2, Dataset: "sessions", Measure: "crash_free", GroupBy: "release"},
		{ID: "status", Title: "How sessions ended", Kind: "bar", Width: 2, Dataset: "sessions", Measure: "count", GroupBy: "status"},
		{ID: "platforms", Title: "Sessions by platform", Kind: "table", Width: 2, Dataset: "sessions", Measure: "count", GroupBy: "platform"},
	}},
	"errors": {"Errors overview", []Widget{
		{ID: "errors", Title: "Errors", Kind: "number", Width: 1, Dataset: "errors", Measure: "count"},
		{ID: "fatal", Title: "Fatal errors", Kind: "number", Width: 1, Dataset: "errors", Measure: "count", Query: "level:fatal"},
		{ID: "users", Title: "Installations with errors", Kind: "number", Width: 1, Dataset: "errors", Measure: "installations"},
		{ID: "logs", Title: "Error log lines", Kind: "number", Width: 1, Dataset: "logs", Measure: "count", Query: "severity:error"},
		{ID: "bytype", Title: "Errors by type", Kind: "line", Width: 4, Dataset: "errors", Measure: "count", GroupBy: "type"},
		{ID: "byrelease", Title: "Errors by release", Kind: "bar", Width: 2, Dataset: "errors", Measure: "count", GroupBy: "release"},
		{ID: "bydevice", Title: "Errors by device", Kind: "table", Width: 2, Dataset: "errors", Measure: "count", GroupBy: "device"},
	}},
	"performance": {"App performance", []Widget{
		{ID: "http", Title: "p95 HTTP call", Kind: "number", Width: 1, Dataset: "spans", Measure: "p95", Query: "op:http.client"},
		{ID: "load", Title: "p95 screen load", Kind: "number", Width: 1, Dataset: "spans", Measure: "p95", Query: "op:ui.load"},
		{ID: "failed", Title: "Failed HTTP calls", Kind: "number", Width: 1, Dataset: "spans", Measure: "count", Query: "op:http.client !status:ok"},
		{ID: "calls", Title: "HTTP calls", Kind: "number", Width: 1, Dataset: "spans", Measure: "count", Query: "op:http.client"},
		{ID: "httptime", Title: "p95 HTTP call by host", Kind: "line", Width: 2, Dataset: "spans", Measure: "p95", GroupBy: "http.host", Query: "op:http.client"},
		{ID: "screens", Title: "Slowest screens", Kind: "bar", Width: 2, Dataset: "spans", Measure: "p95", GroupBy: "description", Query: "op:ui.load"},
		{ID: "slowcalls", Title: "Slowest HTTP calls", Kind: "table", Width: 4, Dataset: "spans", Measure: "p95", GroupBy: "description", Query: "op:http.client"},
	}},
}

// checkDashboard refuses a name, period or widget list a dashboard can't hold, and returns the widgets as stored.
func checkDashboard(name string, days int, widgets []Widget) (string, []byte, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 64 {
		return "", nil, fmt.Errorf("%w: a name is 1 to 64 characters", ErrInvalidArgument)
	}
	if days < 1 || days > 90 {
		return "", nil, fmt.Errorf("%w: the period is 1 to 90 days", ErrInvalidArgument)
	}
	if len(widgets) > maxWidgets {
		return "", nil, fmt.Errorf("%w: a dashboard holds at most %d widgets", ErrInvalidArgument, maxWidgets)
	}
	seen := map[string]bool{}
	for i := range widgets {
		w := &widgets[i]
		w.Title = strings.TrimSpace(w.Title)
		bad := func(why string) error { return fmt.Errorf("%w: widget %d: %s", ErrInvalidArgument, i+1, why) }
		switch n := utf8.RuneCountInString(w.Title); {
		case !widgetIDPattern.MatchString(w.ID) || seen[w.ID]:
			return "", nil, bad("needs its own ID of 1 to 16 lowercase letters and digits")
		case n < 1 || n > 64:
			return "", nil, bad("a title is 1 to 64 characters")
		case !slices.Contains(widgetKinds, w.Kind):
			return "", nil, bad("the kind is number, line, bar or table")
		case !slices.Contains(widgetWidths, w.Width):
			return "", nil, bad("the width is 1, 2 or 4 columns")
		}
		seen[w.ID] = true
		ds, ok := exploreDatasets[w.Dataset]
		spec := ExploreSpec{Dataset: w.Dataset, Measure: w.Measure, GroupBy: w.GroupBy, Query: w.Query, Days: days}
		if ok {
			spec.Days = min(days, ds.maxDays)
		}
		if _, err := checkExplore(spec); err != nil {
			return "", nil, bad(strings.TrimPrefix(err.Error(), ErrInvalidArgument.Error()+": "))
		}
	}
	if widgets == nil {
		widgets = []Widget{}
	}
	raw, err := json.Marshal(widgets)
	if err != nil {
		return "", nil, err
	}
	if len(raw) > maxWidgetsJSON {
		return "", nil, fmt.Errorf("%w: the widgets take more than 16 KiB; remove some or shorten their filters", ErrInvalidArgument)
	}
	return name, raw, nil
}

// ListDashboards returns an app's dashboards by name, without their widgets.
func (s *Service) ListDashboards(ctx context.Context, a Actor, orgID, appID uuid.UUID) ([]Dashboard, error) {
	var out []Dashboard
	err := s.as(ctx, a, orgID, needMonitoringRead, "dashboard.list", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.ListDashboards(ctx, tenantstore.ListDashboardsParams{OrgID: orgID, AppID: appID})
		if err != nil {
			return fmt.Errorf("dashboards: %w", err)
		}
		for _, r := range rows {
			out = append(out, Dashboard{ID: r.ID, Name: r.Name, Days: int(r.Days), WidgetCount: int(r.WidgetCount), Version: int(r.Version),
				UpdatedAt: r.UpdatedAt.Time, UpdatedBy: r.UpdatedByName})
		}
		return nil
	})
	return out, err
}

// GetDashboard returns one dashboard with its widgets.
func (s *Service) GetDashboard(ctx context.Context, a Actor, orgID, appID, id uuid.UUID) (Dashboard, error) {
	var out Dashboard
	err := s.as(ctx, a, orgID, needMonitoringRead, "dashboard.get", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		r, err := q.GetDashboard(ctx, tenantstore.GetDashboardParams{OrgID: orgID, AppID: appID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: dashboard", ErrNotFound)
		}
		if err != nil {
			return fmt.Errorf("dashboard: %w", err)
		}
		out = Dashboard{ID: r.ID, Name: r.Name, Days: int(r.Days), Version: int(r.Version), UpdatedAt: r.UpdatedAt.Time, UpdatedBy: r.UpdatedByName}
		if err := json.Unmarshal(r.Widgets, &out.Widgets); err != nil {
			return fmt.Errorf("dashboard %s: %w", r.ID, err)
		}
		out.WidgetCount = len(out.Widgets)
		return nil
	})
	return out, err
}

// CreateDashboard makes a dashboard from a template, or from the given name, period and widgets (a duplicate or a
// blank one). Members with issues.manage; audited; at most 50 per app.
func (s *Service) CreateDashboard(ctx context.Context, a Actor, orgID, appID uuid.UUID, template, name string, days int, widgets []Widget) (Dashboard, error) {
	if template != "" {
		t, ok := dashboardTemplates[template]
		if !ok {
			return Dashboard{}, fmt.Errorf("%w: the templates are session-health, errors and performance", ErrInvalidArgument)
		}
		if strings.TrimSpace(name) == "" {
			name = t.name
		}
		widgets = slices.Clone(t.widgets)
	}
	if days == 0 {
		days = dashboardDefault
	}
	clean, raw, err := checkDashboard(name, days, widgets)
	if err != nil {
		return Dashboard{}, err
	}
	var out Dashboard
	err = s.as(ctx, a, orgID, needIssuesManage, "dashboard.create", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		n, err := q.CountDashboards(ctx, tenantstore.CountDashboardsParams{OrgID: orgID, AppID: appID})
		if err != nil {
			return err
		}
		if n >= maxDashboards {
			return fmt.Errorf("%w: an app keeps at most %d dashboards", ErrConflict, maxDashboards)
		}
		row, err := q.AddDashboard(ctx, tenantstore.AddDashboardParams{OrgID: orgID, AppID: appID, Name: clean, Days: int16(days), Widgets: raw,
			Actor: uuid.NullUUID{UUID: m.identityID, Valid: m.identityID != uuid.Nil}})
		if err != nil {
			return fmt.Errorf("add dashboard: %w", err)
		}
		out = Dashboard{ID: row.ID, Name: clean, Days: days, Widgets: widgets, WidgetCount: len(widgets), Version: int(row.Version), UpdatedAt: row.UpdatedAt.Time}
		return audit(ctx, q, m, "dashboard.create", "success", "app", appID)
	})
	return out, err
}

// UpdateDashboard saves a dashboard's name, period and widgets if it is still at version; otherwise it is refused as
// a conflict, so an edit made meanwhile isn't lost. Members with issues.manage; audited.
func (s *Service) UpdateDashboard(ctx context.Context, a Actor, orgID, appID, id uuid.UUID, version int, name string, days int, widgets []Widget) (Dashboard, error) {
	clean, raw, err := checkDashboard(name, days, widgets)
	if err != nil {
		return Dashboard{}, err
	}
	var out Dashboard
	err = s.as(ctx, a, orgID, needIssuesManage, "dashboard.update", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		row, err := q.UpdateDashboard(ctx, tenantstore.UpdateDashboardParams{OrgID: orgID, AppID: appID, ID: id, Version: int32(version), Name: clean,
			Days: int16(days), Widgets: raw, Actor: uuid.NullUUID{UUID: m.identityID, Valid: m.identityID != uuid.Nil}})
		if errors.Is(err, pgx.ErrNoRows) {
			if _, gerr := q.GetDashboard(ctx, tenantstore.GetDashboardParams{OrgID: orgID, AppID: appID, ID: id}); errors.Is(gerr, pgx.ErrNoRows) {
				return fmt.Errorf("%w: dashboard", ErrNotFound)
			}
			return fmt.Errorf("%w: someone saved this dashboard since you opened it; reload to see their changes", ErrConflict)
		}
		if err != nil {
			return fmt.Errorf("update dashboard: %w", err)
		}
		out = Dashboard{ID: id, Name: clean, Days: days, Widgets: widgets, WidgetCount: len(widgets), Version: int(row.Version), UpdatedAt: row.UpdatedAt.Time}
		return audit(ctx, q, m, "dashboard.update", "success", "app", appID)
	})
	return out, err
}

// DeleteDashboard deletes a dashboard. Members with issues.manage; audited.
func (s *Service) DeleteDashboard(ctx context.Context, a Actor, orgID, appID, id uuid.UUID) error {
	return s.as(ctx, a, orgID, needIssuesManage, "dashboard.delete", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		n, err := q.DeleteDashboard(ctx, tenantstore.DeleteDashboardParams{OrgID: orgID, AppID: appID, ID: id})
		if err != nil {
			return fmt.Errorf("delete dashboard: %w", err)
		}
		if n == 0 {
			return fmt.Errorf("%w: dashboard", ErrNotFound)
		}
		return audit(ctx, q, m, "dashboard.delete", "success", "app", appID)
	})
}
