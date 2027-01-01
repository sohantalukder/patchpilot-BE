package tenancy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// CodeSettings are an app's code links settings (ADR-0052): the texts as saved, and what they parse to.
type CodeSettings struct {
	CodeMappings, OwnershipRules, Trackers string
	AutoAssign                             bool
	Mappings                               []monitor.CodeMapping
	TrackerList                            []monitor.Tracker
}

// GetCodeSettings returns an app's code mappings, ownership rules and tracker targets. Anyone who reads monitoring.
func (s *Service) GetCodeSettings(ctx context.Context, a Actor, orgID, appID uuid.UUID) (CodeSettings, error) {
	var out CodeSettings
	err := s.as(ctx, a, orgID, needMonitoringRead, "monitoring.code_settings", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		row, err := q.CodeSettings(ctx, tenantstore.CodeSettingsParams{OrgID: orgID, AppID: appID})
		if err != nil {
			return fmt.Errorf("code settings: %w", err)
		}
		out = CodeSettings{CodeMappings: row.CodeMappings, OwnershipRules: row.OwnershipRules, Trackers: row.Trackers, AutoAssign: row.AutoAssign}
		// Saved texts parsed when saved; a parse error here would mean a changed parser, so show them without links.
		out.Mappings, _ = monitor.ParseCodeMappings(row.CodeMappings)
		out.TrackerList, _ = monitor.ParseTrackers(row.Trackers)
		return nil
	})
	return out, err
}

// SetCodeSettings checks and saves an app's code mappings, ownership rules (each email a member's), auto-assign and
// tracker targets. Owners and admins; audited.
func (s *Service) SetCodeSettings(ctx context.Context, a Actor, orgID, appID uuid.UUID, in CodeSettings) error {
	if _, err := monitor.ParseCodeMappings(in.CodeMappings); err != nil {
		return fmt.Errorf("%w: code mappings, %v", ErrInvalidArgument, err)
	}
	rules, err := monitor.ParseOwnership(in.OwnershipRules)
	if err != nil {
		return fmt.Errorf("%w: ownership rules, %v", ErrInvalidArgument, err)
	}
	if _, err := monitor.ParseTrackers(in.Trackers); err != nil {
		return fmt.Errorf("%w: trackers, %v", ErrInvalidArgument, err)
	}
	return s.as(ctx, a, orgID, needAppsManage, "monitoring.code_settings_set", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		emails := make([]string, len(rules))
		for i, r := range rules {
			emails[i] = r.Email
		}
		members, err := q.MembersByEmail(ctx, tenantstore.MembersByEmailParams{OrgID: orgID, Emails: emails})
		if err != nil {
			return fmt.Errorf("members by email: %w", err)
		}
		ids := map[string]uuid.UUID{}
		for _, mb := range members {
			ids[mb.Email] = mb.IdentityID
		}
		for i := range rules {
			id, ok := ids[rules[i].Email]
			if !ok {
				return fmt.Errorf("%w: ownership rules, %s is not a member of this organization", ErrInvalidArgument, rules[i].Email)
			}
			rules[i].Identity, rules[i].Email = id.String(), ""
		}
		owners, err := json.Marshal(rules)
		if err != nil {
			return err
		}
		if err := q.SetCodeSettings(ctx, tenantstore.SetCodeSettingsParams{OrgID: orgID, AppID: appID, CodeMappings: in.CodeMappings,
			OwnershipRules: in.OwnershipRules, OwnershipOwners: owners, AutoAssign: in.AutoAssign, Trackers: in.Trackers}); err != nil {
			return fmt.Errorf("set code settings: %w", err)
		}
		return audit(ctx, q, m, "monitoring.code_settings_set", "success", "app", appID)
	})
}

// ReleaseCommits are the commits one app build was made from, as its CI uploaded them.
type ReleaseCommits struct {
	Platform, AppBuild string
	Commits            []monitor.Commit
	UpdatedAt          time.Time
}

// PutReleaseCommits saves the commits of one app build, replacing an earlier list. API tokens with symbols:write,
// from CI; audited.
func (s *Service) PutReleaseCommits(ctx context.Context, a Actor, orgID, appID uuid.UUID, platform, appVersion, appBuild string, commits []monitor.Commit) (int, error) {
	if err := checkBuild(platform, appVersion, appBuild); err != nil {
		return 0, err
	}
	list, err := monitor.CleanCommits(commits)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", ErrInvalidArgument, err)
	}
	body, err := json.Marshal(list)
	if err != nil {
		return 0, err
	}
	err = s.as(ctx, a, orgID, needSymbolsWrite, "monitoring.commits", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		if err := q.PutReleaseCommits(ctx, tenantstore.PutReleaseCommitsParams{OrgID: orgID, AppID: appID, Platform: platform,
			AppVersion: appVersion, AppBuild: appBuild, Commits: body}); err != nil {
			return fmt.Errorf("put commits: %w", err)
		}
		return audit(ctx, q, m, "monitoring.commits", "success", "app", appID)
	})
	return len(list), err
}

// releaseCommits reads one build's commits; none when its CI uploaded none.
func releaseCommits(ctx context.Context, q *tenantstore.Queries, orgID, appID uuid.UUID, platform, appVersion, appBuild string) (ReleaseCommits, bool, error) {
	row, err := q.ReleaseCommits(ctx, tenantstore.ReleaseCommitsParams{OrgID: orgID, AppID: appID, Platform: platform, AppVersion: appVersion, AppBuild: appBuild})
	if errors.Is(err, pgx.ErrNoRows) {
		return ReleaseCommits{}, false, nil
	}
	if err != nil {
		return ReleaseCommits{}, false, fmt.Errorf("commits: %w", err)
	}
	out := ReleaseCommits{UpdatedAt: row.UpdatedAt.Time}
	return out, true, json.Unmarshal(row.Commits, &out.Commits)
}

// GetReleaseCommits returns the commits of one app build, or with no platform and build the newest upload for the
// version; NotFound when its CI uploaded none.
func (s *Service) GetReleaseCommits(ctx context.Context, a Actor, orgID, appID uuid.UUID, platform, appVersion, appBuild string) (ReleaseCommits, error) {
	latest := platform == "" && appBuild == ""
	if latest && (appVersion == "" || len(appVersion) > 64) {
		return ReleaseCommits{}, fmt.Errorf("%w: appVersion is 1 to 64 characters", ErrInvalidArgument)
	}
	if !latest {
		if err := checkBuild(platform, appVersion, appBuild); err != nil {
			return ReleaseCommits{}, err
		}
	}
	var out ReleaseCommits
	err := s.as(ctx, a, orgID, needMonitoringRead, "monitoring.commits_read", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		if latest {
			row, err := q.LatestReleaseCommits(ctx, tenantstore.LatestReleaseCommitsParams{OrgID: orgID, AppID: appID, AppVersion: appVersion})
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("%w: no commits were uploaded for this version", ErrNotFound)
			}
			if err != nil {
				return fmt.Errorf("commits: %w", err)
			}
			out = ReleaseCommits{Platform: row.Platform, AppBuild: row.AppBuild, UpdatedAt: row.UpdatedAt.Time}
			return json.Unmarshal(row.Commits, &out.Commits)
		}
		var ok bool
		var err error
		if out, ok, err = releaseCommits(ctx, q, orgID, appID, platform, appVersion, appBuild); err == nil && !ok {
			err = fmt.Errorf("%w: no commits were uploaded for this build", ErrNotFound)
		}
		out.Platform, out.AppBuild = platform, appBuild
		return err
	})
	return out, err
}

// IssueLink is a link from an issue to a tracker issue.
type IssueLink struct {
	ID            uuid.UUID
	URL           string
	CreatedBy     uuid.UUID
	CreatedByName string
	CreatedAt     time.Time
}

// CodeQuery is what the console knows of the event it shows: its build and the files and type of its stack.
type CodeQuery struct {
	Number                         int32
	Platform, AppVersion, AppBuild string
	// Files are the event's in-app frame files, the failing frame first; at most 50.
	Files []string
	Type  string
}

// IssueCode is the code side of an issue: suspect commits, the owner ownership rules suggest, and its tracker links.
type IssueCode struct {
	HasCommits bool
	Suspects   []monitor.Suspect
	// OwnerID is uuid.Nil when no rule matched or the member left.
	OwnerID   uuid.UUID
	OwnerName string
	OwnerRule string
	Links     []IssueLink
}

// GetIssueCode returns an issue's suspect commits for the event's build, its suggested owner and its links.
func (s *Service) GetIssueCode(ctx context.Context, a Actor, orgID, appID uuid.UUID, in CodeQuery) (IssueCode, error) {
	if in.Number < 1 || len(in.Files) > 50 || len(in.Type) > 256 {
		return IssueCode{}, fmt.Errorf("%w: a number, at most 50 files and a type of at most 256 bytes", ErrInvalidArgument)
	}
	for _, f := range in.Files {
		if len(f) > 512 {
			return IssueCode{}, fmt.Errorf("%w: a file is at most 512 bytes", ErrInvalidArgument)
		}
	}
	var out IssueCode
	err := s.as(ctx, a, orgID, needMonitoringRead, "monitoring.issue_code", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		settings, err := q.CodeSettings(ctx, tenantstore.CodeSettingsParams{OrgID: orgID, AppID: appID})
		if err != nil {
			return fmt.Errorf("code settings: %w", err)
		}
		if checkBuild(in.Platform, in.AppVersion, in.AppBuild) == nil {
			rc, ok, err := releaseCommits(ctx, q, orgID, appID, in.Platform, in.AppVersion, in.AppBuild)
			if err != nil {
				return err
			}
			mappings, _ := monitor.ParseCodeMappings(settings.CodeMappings)
			out.HasCommits, out.Suspects = ok, monitor.SuspectCommits(in.Files, rc.Commits, mappings)
		}
		var rules []monitor.OwnerRule
		if err := json.Unmarshal(settings.OwnershipOwners, &rules); err != nil {
			return fmt.Errorf("ownership owners: %w", err)
		}
		top := ""
		if len(in.Files) > 0 {
			top = in.Files[0]
		}
		if i := monitor.Owner(rules, top, in.Type); i >= 0 {
			if id, err := uuid.Parse(rules[i].Identity); err == nil {
				name, err := q.MemberName(ctx, tenantstore.MemberNameParams{OrgID: orgID, IdentityID: id})
				switch {
				case err == nil:
					out.OwnerID, out.OwnerName, out.OwnerRule = id, name, rules[i].Kind+":"+rules[i].Glob
				case !errors.Is(err, pgx.ErrNoRows):
					return fmt.Errorf("owner: %w", err)
				}
			}
		}
		links, err := q.IssueLinks(ctx, tenantstore.IssueLinksParams{OrgID: orgID, AppID: appID, Number: in.Number})
		if err != nil {
			return fmt.Errorf("issue links: %w", err)
		}
		for _, l := range links {
			out.Links = append(out.Links, IssueLink{ID: l.ID, URL: l.Url, CreatedBy: l.CreatedBy, CreatedByName: l.CreatedByName, CreatedAt: l.CreatedAt.Time})
		}
		return nil
	})
	return out, err
}

// AddIssueLink links an issue to a tracker issue's https URL, at most 20 per issue. Members who triage issues; recorded
// in the activity and audited.
func (s *Service) AddIssueLink(ctx context.Context, a Actor, orgID, appID uuid.UUID, number int32, url string) (IssueLink, error) {
	url = strings.TrimSpace(url)
	if number < 1 || !strings.HasPrefix(url, "https://") || len(url) > 2048 || strings.ContainsAny(url, " \t\r\n") || len(url) <= len("https://") {
		return IssueLink{}, fmt.Errorf("%w: a link is an https URL of at most 2,048 characters", ErrInvalidArgument)
	}
	var out IssueLink
	err := s.as(ctx, a, orgID, needIssuesManage, "issue.link_add", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		row, err := q.AddIssueLink(ctx, tenantstore.AddIssueLinkParams{OrgID: orgID, AppID: appID, Number: number, Url: url, CreatedBy: m.identityID})
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: the issue doesn't exist, already has this link, or has 20 links", ErrInvalidArgument)
		}
		if err != nil {
			return fmt.Errorf("add link: %w", err)
		}
		if err := q.AddLinkActivity(ctx, tenantstore.AddLinkActivityParams{OrgID: orgID, AppID: appID, IssueID: row.IssueID,
			ActorID: uuid.NullUUID{UUID: m.identityID, Valid: true}, Value: pgtype.Text{String: "added", Valid: true}}); err != nil {
			return fmt.Errorf("link activity: %w", err)
		}
		out = IssueLink{ID: row.ID, URL: url, CreatedBy: m.identityID, CreatedAt: row.CreatedAt.Time}
		return audit(ctx, q, m, "issue.link_add", "success", "app", appID)
	})
	return out, err
}

// RemoveIssueLink removes a link from an issue. Members who triage issues; recorded in the activity and audited.
func (s *Service) RemoveIssueLink(ctx context.Context, a Actor, orgID, appID uuid.UUID, number int32, id uuid.UUID) error {
	return s.as(ctx, a, orgID, needIssuesManage, "issue.link_remove", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		row, err := q.RemoveIssueLink(ctx, tenantstore.RemoveIssueLinkParams{OrgID: orgID, AppID: appID, ID: id, Number: number})
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: link", ErrNotFound)
		}
		if err != nil {
			return fmt.Errorf("remove link: %w", err)
		}
		if err := q.AddLinkActivity(ctx, tenantstore.AddLinkActivityParams{OrgID: orgID, AppID: appID, IssueID: row.IssueID,
			ActorID: uuid.NullUUID{UUID: m.identityID, Valid: true}, Value: pgtype.Text{String: "removed", Valid: true}}); err != nil {
			return fmt.Errorf("link activity: %w", err)
		}
		return audit(ctx, q, m, "issue.link_remove", "success", "app", appID)
	})
}
