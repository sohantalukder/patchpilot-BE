package tenancy

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// maxSavedSearches is how many saved searches one member keeps per app.
const maxSavedSearches = 20

// SavedSearch is a member's named Issues filter for one app, with its period in days.
type SavedSearch struct {
	ID        uuid.UUID
	Name      string
	Filter    IssueFilter
	Days      int
	CreatedAt time.Time
}

// savedFilter is how a saved search's filter is stored.
type savedFilter struct {
	IssueFilter
	Days int `json:"days"`
}

// SetIssueBookmark bookmarks an issue for the caller, or removes the bookmark.
func (s *Service) SetIssueBookmark(ctx context.Context, a Actor, orgID, appID uuid.UUID, number int32, on bool) error {
	return s.as(ctx, a, orgID, needMonitoringRead, "issue.bookmark", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		if !on {
			return q.RemoveIssueBookmark(ctx, tenantstore.RemoveIssueBookmarkParams{OrgID: orgID, AppID: appID, IdentityID: m.identityID, Number: number})
		}
		if _, err := q.AddIssueBookmark(ctx, tenantstore.AddIssueBookmarkParams{OrgID: orgID, AppID: appID, IdentityID: m.identityID, Number: number}); err != nil {
			return fmt.Errorf("bookmark: %w", err)
		}
		if _, err := q.IssueByNumber(ctx, tenantstore.IssueByNumberParams{OrgID: orgID, AppID: appID, Number: number, Me: m.identityID}); err != nil {
			return notFound(err, "issue")
		}
		return nil
	})
}

// ListSavedSearches returns the caller's saved searches for an app, oldest first.
func (s *Service) ListSavedSearches(ctx context.Context, a Actor, orgID, appID uuid.UUID) ([]SavedSearch, error) {
	var out []SavedSearch
	err := s.as(ctx, a, orgID, needMonitoringRead, "issue.saved_searches", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.ListSavedSearches(ctx, tenantstore.ListSavedSearchesParams{OrgID: orgID, AppID: appID, IdentityID: m.identityID})
		if err != nil {
			return fmt.Errorf("saved searches: %w", err)
		}
		for _, r := range rows {
			var f savedFilter
			if err := json.Unmarshal(r.Filter, &f); err != nil {
				return fmt.Errorf("saved search %s: %w", r.ID, err)
			}
			out = append(out, SavedSearch{ID: r.ID, Name: r.Name, Filter: f.IssueFilter, Days: f.Days, CreatedAt: r.CreatedAt.Time})
		}
		return nil
	})
	return out, err
}

// SaveSearch keeps a named Issues filter for the caller; at most 20 per app.
// The filter is checked as ListIssues would check it.
func (s *Service) SaveSearch(ctx context.Context, a Actor, orgID, appID uuid.UUID, name string, f IssueFilter, days int) (SavedSearch, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 64 {
		return SavedSearch{}, fmt.Errorf("%w: a name is 1 to 64 characters", ErrInvalidArgument)
	}
	if days == 0 {
		days = 14
	}
	if _, err := issueSince(days); err != nil {
		return SavedSearch{}, err
	}
	if err := checkIssueFilter(f); err != nil {
		return SavedSearch{}, err
	}
	raw, err := json.Marshal(savedFilter{IssueFilter: f, Days: days})
	if err != nil {
		return SavedSearch{}, err
	}
	var out SavedSearch
	err = s.as(ctx, a, orgID, needMonitoringRead, "issue.saved_search_add", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		n, err := q.CountSavedSearches(ctx, tenantstore.CountSavedSearchesParams{OrgID: orgID, AppID: appID, IdentityID: m.identityID})
		if err != nil {
			return err
		}
		if n >= maxSavedSearches {
			return fmt.Errorf("%w: you keep at most %d saved searches per app", ErrConflict, maxSavedSearches)
		}
		row, err := q.AddSavedSearch(ctx, tenantstore.AddSavedSearchParams{OrgID: orgID, AppID: appID, IdentityID: m.identityID, Name: name, Filter: raw})
		if err != nil {
			return fmt.Errorf("save search: %w", err)
		}
		out = SavedSearch{ID: row.ID, Name: name, Filter: f, Days: days, CreatedAt: row.CreatedAt.Time}
		return nil
	})
	return out, err
}

// DeleteSavedSearch deletes one of the caller's saved searches.
func (s *Service) DeleteSavedSearch(ctx context.Context, a Actor, orgID, appID, id uuid.UUID) error {
	return s.as(ctx, a, orgID, needMonitoringRead, "issue.saved_search_delete", func(q *tenantstore.Queries, m member) error {
		n, err := q.DeleteSavedSearch(ctx, tenantstore.DeleteSavedSearchParams{OrgID: orgID, AppID: appID, ID: id, IdentityID: m.identityID})
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("%w: no saved search of yours with this ID", ErrNotFound)
		}
		return nil
	})
}

// GroupingRules returns an app's grouping rules text (monitor.ParseRules).
func (s *Service) GroupingRules(ctx context.Context, a Actor, orgID, appID uuid.UUID) (string, error) {
	var out string
	err := s.as(ctx, a, orgID, needMonitoringRead, "monitoring.grouping_rules", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		var err error
		out, err = q.GetGroupingRules(ctx, tenantstore.GetGroupingRulesParams{OrgID: orgID, AppID: appID})
		return err
	})
	return out, err
}

// SetGroupingRules replaces an app's grouping rules after checking every
// line; they apply to errors that arrive from then on. Owners and admins; audited.
func (s *Service) SetGroupingRules(ctx context.Context, a Actor, orgID, appID uuid.UUID, text string) error {
	if _, err := monitor.ParseRules(text); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidArgument, err)
	}
	return s.as(ctx, a, orgID, needAppsManage, "monitoring.grouping_rules_set", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		if err := q.SetGroupingRules(ctx, tenantstore.SetGroupingRulesParams{OrgID: orgID, AppID: appID, GroupingRules: text}); err != nil {
			return fmt.Errorf("set grouping rules: %w", err)
		}
		return audit(ctx, q, m, "monitoring.grouping_rules_set", "success", "app", appID)
	})
}

// ScrubRules returns an app's scrubbing rules text (ADR-0051 §8).
func (s *Service) ScrubRules(ctx context.Context, a Actor, orgID, appID uuid.UUID) (string, error) {
	var out string
	err := s.as(ctx, a, orgID, needMonitoringRead, "monitoring.scrub_rules", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		var err error
		out, err = q.GetScrubRules(ctx, tenantstore.GetScrubRulesParams{OrgID: orgID, AppID: appID})
		return err
	})
	return out, err
}

// SetScrubRules replaces an app's scrubbing rules after checking every line; ingest applies them to records that
// arrive from then on. Owners and admins; audited.
func (s *Service) SetScrubRules(ctx context.Context, a Actor, orgID, appID uuid.UUID, text string) error {
	if _, err := monitor.ParseScrubRules(text); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidArgument, err)
	}
	return s.as(ctx, a, orgID, needAppsManage, "monitoring.scrub_rules_set", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		if err := q.SetScrubRules(ctx, tenantstore.SetScrubRulesParams{OrgID: orgID, AppID: appID, ScrubRules: text}); err != nil {
			return fmt.Errorf("set scrub rules: %w", err)
		}
		return audit(ctx, q, m, "monitoring.scrub_rules_set", "success", "app", appID)
	})
}
