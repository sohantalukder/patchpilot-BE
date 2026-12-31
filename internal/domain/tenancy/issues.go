package tenancy

import (
	"context"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// Issue is one group of errors (ADR-0036 §18) with its counts over a period.
type Issue struct {
	ID                                 uuid.UUID
	Number                             int
	Type, Message, Culprit, Language   string
	Mechanism                          string
	Handled                            bool
	Platforms                          []string
	State                              string
	Unsymbolicated, Overflow           bool
	FirstSeen, LastSeen                time.Time
	FirstAppVersion, LastAppVersion    string
	RegressedAt, ResolvedAt            time.Time
	TotalEvents, Events, Installations int64
	// Daily are the period's events per UTC day, oldest first.
	Daily []int64
}

// IssueFilter narrows ListIssues; zero members don't filter.
type IssueFilter struct {
	State, Platform, AppVersion string
	VerifiedOnly                bool
}

// IssuePage is a page of issues.
type IssuePage struct {
	Issues []Issue
	Next   string
}

// VersionCount is how many kept events of an issue came from one app version.
type VersionCount struct {
	AppVersion string
	Events     int64
}

// IssueEvent is one kept error, decoded.
type IssueEvent struct {
	ID                        uuid.UUID
	Time                      time.Time
	Platform, Installation    string
	Verified                  bool
	SDK, AppVersion, AppBuild string
	UpdateID, Channel         string
	Error                     monitor.Error
	Device                    map[string]any
	// UserHash is set only when the caller asked for it and may see it.
	UserHash string
	// ScreenshotState is "waiting", "ready", "rejected" or "deleted" when
	// Error.Screenshot is set, which happens only with sensitive reads.
	ScreenshotState string
	// FramesState is the same for Error.Frames.
	FramesState string
}

// MonitoredInstallation is one installation records came from, by short ID.
type MonitoredInstallation struct {
	ID, Platform, AppVersion string
	LastSeen                 time.Time
}

// TimelineEntry is one session, kept error or log line of an installation.
type TimelineEntry struct {
	Time                    time.Time
	Kind                    string
	SessionID               uuid.UUID
	Title, Text, AppVersion string
	IssueNumber             int
}

var (
	issueStates          = []string{"unresolved", "resolved", "ignored"}
	needMonitoringSecret = need{perm: authz.MonitoringSensitive}
	needIssuesManage     = need{perm: authz.IssuesManage}
	shortIDPattern       = regexp.MustCompile(`^[0-9a-f]{8,16}$`)
	userHashPattern      = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

// shortIDLen is the installation short ID's length in bytes of the keyed hash (16 hexadecimal characters).
const shortIDLen = 8

func shortID(hash []byte) string { return hex.EncodeToString(hash[:min(len(hash), shortIDLen)]) }

// issueSince is the start of a period of days days (1 to 90, default 14), today included.
func issueSince(days int) (time.Time, error) {
	if days == 0 {
		days = 14
	}
	if days < 1 || days > 90 {
		return time.Time{}, fmt.Errorf("%w: days must be 1 to 90", ErrInvalidArgument)
	}
	return time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 1-days), nil
}

func issueFromRow(r tenantstore.ListIssuesRow) Issue {
	return Issue{ID: r.ID, Number: int(r.Number), Type: r.Type, Message: r.Message, Culprit: r.Culprit, Language: r.Language, Mechanism: r.Mechanism,
		Handled: r.Handled, Platforms: r.Platforms, State: r.State, Unsymbolicated: r.Unsymbolicated, Overflow: r.Overflow,
		FirstSeen: r.FirstSeen.Time, LastSeen: r.LastSeen.Time, FirstAppVersion: r.FirstAppVersion, LastAppVersion: r.LastAppVersion,
		RegressedAt: r.RegressedAt.Time, ResolvedAt: r.ResolvedAt.Time, TotalEvents: r.TotalEvents, Events: r.Events, Installations: r.Installations}
}

// addDaily fills each issue's Daily from one query, one entry per day since since.
func addDaily(ctx context.Context, q *tenantstore.Queries, orgID, appID uuid.UUID, since time.Time, verified bool, issues []Issue) error {
	if len(issues) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(issues))
	for i, is := range issues {
		ids[i] = is.ID
	}
	rows, err := q.IssueDaily(ctx, tenantstore.IssueDailyParams{OrgID: orgID, AppID: appID, IssueIds: ids,
		Since: pgtype.Timestamptz{Time: since, Valid: true}, VerifiedOnly: verified})
	if err != nil {
		return fmt.Errorf("issue daily: %w", err)
	}
	days := int(time.Now().UTC().Truncate(24*time.Hour).Sub(since).Hours()/24) + 1
	byID := map[uuid.UUID][]int64{}
	for _, id := range ids {
		byID[id] = make([]int64, days)
	}
	for _, r := range rows {
		if d := int(r.Day.Time.Sub(since).Hours() / 24); d >= 0 && d < days {
			byID[r.IssueID][d] = r.Events
		}
	}
	for i := range issues {
		issues[i].Daily = byID[issues[i].ID]
	}
	return nil
}

// ListIssues returns a page of an app's issues seen in the period, most recently seen first.
func (s *Service) ListIssues(ctx context.Context, a Actor, orgID, appID uuid.UUID, days int, f IssueFilter, p paging.Request) (IssuePage, error) {
	since, err := issueSince(days)
	if err != nil {
		return IssuePage{}, err
	}
	if (f.State != "" && !slices.Contains(issueStates, f.State)) || (f.Platform != "" && f.Platform != "android" && f.Platform != "ios") {
		return IssuePage{}, fmt.Errorf("%w: unknown state or platform", ErrInvalidArgument)
	}
	afterSeen, afterID, cursorErr := paging.TimeArgs(p.Token)
	size, _, err := checkPage(p, 200, cursorErr)
	if err != nil {
		return IssuePage{}, err
	}
	var out IssuePage
	err = s.as(ctx, a, orgID, needMonitoringRead, "issue.list", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.ListIssues(ctx, tenantstore.ListIssuesParams{OrgID: orgID, AppID: appID, Since: pgtype.Timestamptz{Time: since, Valid: true},
			VerifiedOnly: f.VerifiedOnly, State: f.State, Platform: f.Platform, AppVersion: f.AppVersion, AfterSeen: afterSeen, AfterID: afterID, MaxRows: size + 1})
		if err != nil {
			return fmt.Errorf("list issues: %w", err)
		}
		rows, out.Next = paging.Trim(rows, size, func(r tenantstore.ListIssuesRow) string { return paging.TimeToken(r.LastSeen.Time, r.ID) })
		for _, r := range rows {
			out.Issues = append(out.Issues, issueFromRow(r))
		}
		return addDaily(ctx, q, orgID, appID, since, f.VerifiedOnly, out.Issues)
	})
	return out, err
}

// GetIssue returns one issue by number with its period counts and app versions.
func (s *Service) GetIssue(ctx context.Context, a Actor, orgID, appID uuid.UUID, number, days int, verified bool) (Issue, []VersionCount, error) {
	since, err := issueSince(days)
	if err != nil {
		return Issue{}, nil, err
	}
	var out Issue
	var versions []VersionCount
	err = s.as(ctx, a, orgID, needMonitoringRead, "issue.get", func(q *tenantstore.Queries, _ member) error {
		row, err := q.IssueByNumber(ctx, tenantstore.IssueByNumberParams{OrgID: orgID, AppID: appID, Number: int32(number),
			Since: pgtype.Timestamptz{Time: since, Valid: true}, VerifiedOnly: verified})
		if err != nil {
			return notFound(err, "issue")
		}
		out = issueFromRow(tenantstore.ListIssuesRow(row))
		list := []Issue{out}
		if err := addDaily(ctx, q, orgID, appID, since, verified, list); err != nil {
			return err
		}
		out = list[0]
		vs, err := q.IssueVersions(ctx, tenantstore.IssueVersionsParams{OrgID: orgID, AppID: appID, IssueID: out.ID, Since: pgtype.Timestamptz{Time: since, Valid: true}})
		if err != nil {
			return fmt.Errorf("issue versions: %w", err)
		}
		for _, v := range vs {
			versions = append(versions, VersionCount{AppVersion: v.AppVersion, Events: v.Events})
		}
		return nil
	})
	return out, versions, err
}

// ListIssueEvents returns a page of an issue's kept events, newest first.
// includeUser adds user ID hashes and source lines: it needs
// monitoring.sensitive and is audited.
func (s *Service) ListIssueEvents(ctx context.Context, a Actor, orgID, appID uuid.UUID, number int, p paging.Request, includeUser bool) ([]IssueEvent, string, error) {
	afterTime, afterID, cursorErr := paging.TimeArgs(p.Token)
	if cursorErr != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrInvalidArgument, paging.ErrInvalid)
	}
	size := paging.Size(p.Size, 1, 50)
	n, action := needMonitoringRead, "issue.events"
	if includeUser {
		n, action = needMonitoringSecret, "monitoring.sensitive_read"
	}
	var out []IssueEvent
	var next string
	err := s.as(ctx, a, orgID, n, action, func(q *tenantstore.Queries, m member) error {
		issue, err := q.IssueByNumber(ctx, tenantstore.IssueByNumberParams{OrgID: orgID, AppID: appID, Number: int32(number), Since: pgtype.Timestamptz{Time: time.Now(), Valid: true}})
		if err != nil {
			return notFound(err, "issue")
		}
		rows, err := q.IssueEvents(ctx, tenantstore.IssueEventsParams{OrgID: orgID, AppID: appID, IssueID: issue.ID, AfterTime: afterTime, AfterID: afterID, MaxRows: size + 1})
		if err != nil {
			return fmt.Errorf("issue events: %w", err)
		}
		rows, next = paging.Trim(rows, size, func(r tenantstore.IssueEventsRow) string { return paging.TimeToken(r.OccurredAt.Time, r.ID) })
		for _, r := range rows {
			ev := IssueEvent{ID: r.ID, Time: r.OccurredAt.Time, Platform: r.Platform, Installation: shortID(r.InstallationHash), Verified: r.Verified,
				SDK: r.SdkName + " " + r.SdkVersion, AppVersion: r.AppVersion, Channel: r.Channel.String}
			if r.UpdateID.Valid {
				ev.UpdateID = r.UpdateID.UUID.String()
			}
			var sess struct {
				AppBuild string `json:"app_build"`
			}
			if err := errors.Join(json.Unmarshal(r.Record, &ev.Error), json.Unmarshal(r.Session, &sess), json.Unmarshal(r.Device, &ev.Device)); err != nil {
				return fmt.Errorf("event %s: %w", r.ID, err)
			}
			ev.AppBuild = sess.AppBuild
			if includeUser && ev.Error.User != nil {
				ev.UserHash = ev.Error.User.IDHash
			}
			ev.Error.User = nil
			if !includeUser {
				ev.Error.Screenshot, ev.Error.Frames = nil, nil
				for i := range ev.Error.Exceptions {
					for j := range ev.Error.Exceptions[i].Frames {
						ev.Error.Exceptions[i].Frames[j].Context = nil
					}
				}
			}
			out = append(out, ev)
		}
		if !includeUser {
			return nil
		}
		states, err := eventScreenshots(ctx, q, orgID, appID, out)
		if err != nil {
			return err
		}
		for i := range out {
			if sh := out[i].Error.Screenshot; sh != nil {
				out[i].ScreenshotState = screenshotState(states[sh.ID])
			}
			if f := out[i].Error.Frames; f != nil {
				out[i].FramesState = screenshotState(states[f.ID])
			}
		}
		return audit(ctx, q, m, "monitoring.sensitive_read", "success", "app", appID)
	})
	return out, next, err
}

// SetIssueState resolves, ignores or reopens up to 100 issues and returns how
// many changed. Owners, admins, developers and release managers; audited.
func (s *Service) SetIssueState(ctx context.Context, a Actor, orgID, appID uuid.UUID, numbers []int32, state string) (int, error) {
	if !slices.Contains(issueStates, state) || len(numbers) == 0 || len(numbers) > 100 {
		return 0, fmt.Errorf("%w: state must be unresolved, resolved or ignored, for 1 to 100 issues", ErrInvalidArgument)
	}
	changed := 0
	err := s.as(ctx, a, orgID, needIssuesManage, "issue."+state, func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		n, err := q.SetIssueState(ctx, tenantstore.SetIssueStateParams{OrgID: orgID, AppID: appID, Numbers: numbers, State: state})
		if err != nil {
			return fmt.Errorf("set issue state: %w", err)
		}
		changed = int(n)
		return audit(ctx, q, m, "issue."+state, "success", "app", appID)
	})
	return changed, err
}

// FindInstallations finds up to 20 installations by short ID prefix (8 to 16
// hexadecimal characters) or by user ID hash (32), which needs monitoring.sensitive and is audited.
func (s *Service) FindInstallations(ctx context.Context, a Actor, orgID, appID uuid.UUID, query string) ([]MonitoredInstallation, error) {
	byUser := userHashPattern.MatchString(query)
	if !byUser && (!shortIDPattern.MatchString(query) || len(query)%2 != 0) {
		return nil, fmt.Errorf("%w: enter a short ID (8 to 16 hexadecimal characters) or a user ID hash", ErrInvalidArgument)
	}
	n, action := needMonitoringRead, "monitoring.installation_find"
	if byUser {
		n, action = needMonitoringSecret, "monitoring.sensitive_read"
	}
	var out []MonitoredInstallation
	err := s.as(ctx, a, orgID, n, action, func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		if byUser {
			rows, err := q.InstallationsByUser(ctx, tenantstore.InstallationsByUserParams{OrgID: orgID, AppID: appID, UserHash: query})
			if err != nil {
				return fmt.Errorf("installations by user: %w", err)
			}
			for _, r := range rows {
				out = append(out, MonitoredInstallation{ID: shortID(r.InstallationHash), Platform: r.Platform, AppVersion: r.AppVersion, LastSeen: r.LastSeen.Time})
			}
			return audit(ctx, q, m, "monitoring.sensitive_read", "success", "app", appID)
		}
		prefix, _ := hex.DecodeString(query)
		rows, err := q.InstallationsByPrefix(ctx, tenantstore.InstallationsByPrefixParams{OrgID: orgID, AppID: appID, N: int32(len(prefix)), Prefix: prefix})
		if err != nil {
			return fmt.Errorf("installations by prefix: %w", err)
		}
		for _, r := range rows {
			out = append(out, MonitoredInstallation{ID: shortID(r.InstallationHash), Platform: r.Platform, AppVersion: r.AppVersion, LastSeen: r.LastSeen.Time})
		}
		return nil
	})
	return out, err
}

// installationHash resolves a full short ID to the installation's keyed hash, or NotFound.
func installationHash(ctx context.Context, q *tenantstore.Queries, orgID, appID uuid.UUID, id string) ([]byte, error) {
	prefix, err := hex.DecodeString(id)
	if err != nil || len(prefix) != shortIDLen {
		return nil, fmt.Errorf("%w: an installation's short ID is 16 hexadecimal characters", ErrInvalidArgument)
	}
	rows, err := q.InstallationsByPrefix(ctx, tenantstore.InstallationsByPrefixParams{OrgID: orgID, AppID: appID, N: shortIDLen, Prefix: prefix})
	if err != nil {
		return nil, fmt.Errorf("installation: %w", err)
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	return rows[0].InstallationHash, nil
}

// InstallationRecords returns an installation's newest sessions, kept errors
// and logs (at most 100 of each), newest first.
func (s *Service) InstallationRecords(ctx context.Context, a Actor, orgID, appID uuid.UUID, id string) ([]TimelineEntry, error) {
	var out []TimelineEntry
	err := s.as(ctx, a, orgID, needMonitoringRead, "monitoring.installation_records", func(q *tenantstore.Queries, _ member) error {
		hash, err := installationHash(ctx, q, orgID, appID, id)
		if err != nil {
			return err
		}
		rows, err := q.InstallationRecords(ctx, tenantstore.InstallationRecordsParams{OrgID: orgID, AppID: appID, InstallationHash: hash})
		if err != nil {
			return fmt.Errorf("installation records: %w", err)
		}
		for _, r := range rows {
			out = append(out, TimelineEntry{Time: r.T.Time, Kind: r.Kind, SessionID: r.SessionID, Title: r.Title, Text: r.Body,
				IssueNumber: int(r.IssueNumber), AppVersion: r.AppVersion})
		}
		return nil
	})
	return out, err
}

// DeleteInstallationRecords queues the deletion of an installation's stored
// records (ADR-0036 §27). Owners and admins; audited.
func (s *Service) DeleteInstallationRecords(ctx context.Context, a Actor, orgID, appID uuid.UUID, id string) error {
	return s.as(ctx, a, orgID, needAppsManage, "monitoring.installation_deleted", func(q *tenantstore.Queries, m member) error {
		hash, err := installationHash(ctx, q, orgID, appID, id)
		if err != nil {
			return err
		}
		if err := q.RequestInstallationDeletion(ctx, tenantstore.RequestInstallationDeletionParams{OrgID: orgID, AppID: appID, InstallationHash: hash}); err != nil {
			return fmt.Errorf("request deletion: %w", err)
		}
		return audit(ctx, q, m, "monitoring.installation_deleted", "success", "app", appID)
	})
}
