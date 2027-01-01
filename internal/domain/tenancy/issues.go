package tenancy

import (
	"context"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// Issue is one group of errors (ADR-0036 §18) with its counts over a period.
type Issue struct {
	ID                               uuid.UUID
	Number                           int
	Type, Message, Culprit, Language string
	Mechanism                        string
	Handled                          bool
	Platforms                        []string
	State                            string
	// Priority is high, medium or low; Substatus is new, ongoing, escalating or regressed.
	Priority, Substatus string
	// AssigneeID is the assigned member's identity, uuid.Nil for nobody; AssigneeName their display name or email.
	AssigneeID   uuid.UUID
	AssigneeName string
	// ResolvedVersion is set when the issue was resolved in the next release: it regresses only on a newer app version.
	ResolvedVersion string
	// IgnoreUntil, IgnoreEventsLeft and IgnoreUntilEscalating are an ignored issue's conditions for coming back.
	IgnoreUntil           time.Time
	IgnoreEventsLeft      int
	IgnoreUntilEscalating bool
	// Bookmarked says the caller bookmarked the issue; ForReview that it is open, new, regressed or escalating, and not marked reviewed since.
	Bookmarked, ForReview bool
	// Hourly is the last 24 UTC hours' events, oldest first; SeenBy who opened the issue (GetIssue only).
	Hourly                             []int64
	SeenBy                             []SeenBy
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
	Priority, Substatus         string
	// Assignee is "", "none" or a member's identity ID.
	Assignee string
	// Search matches type, message and culprit, or "#12" an issue number.
	Search string
	// Query is an Issues query (ADR-0043), applied with the other members.
	Query string
	// Sort is "" or last_seen, first_seen, events, installations or priority.
	Sort string
	// BookmarkedOnly keeps the issues the caller bookmarked.
	BookmarkedOnly bool
	VerifiedOnly   bool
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
	// FirstSeen is the first kept event of the version, for release markers.
	FirstSeen time.Time
}

// SeenBy is a member who opened an issue page, and when last.
type SeenBy struct {
	IdentityID uuid.UUID
	Name       string
	At         time.Time
}

// IssueEvent is one kept error, decoded.
type IssueEvent struct {
	ID                     uuid.UUID
	Time                   time.Time
	Platform, Installation string
	// SessionID is the session the error happened in, for its replay (ADR-0056 §4).
	SessionID                 uuid.UUID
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
	// FileStates are the same for each of Error.Attachments, by ID (since S6).
	FileStates map[uuid.UUID]string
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
	issuePriorities      = []string{"high", "medium", "low"}
	issueSubstatuses     = []string{"new", "ongoing", "escalating", "regressed"}
	issueSorts           = []string{"", "last_seen", "first_seen", "events", "installations", "priority"}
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
		Handled: r.Handled, Platforms: r.Platforms, State: r.State, Priority: r.Priority, Substatus: r.Substatus, AssigneeID: r.AssigneeID.UUID, AssigneeName: r.AssigneeName,
		ResolvedVersion: r.ResolvedVersion.String, IgnoreUntil: r.IgnoreUntil.Time, IgnoreEventsLeft: int(r.IgnoreEventsLeft.Int32),
		IgnoreUntilEscalating: r.IgnoreUntilEscalating, Bookmarked: r.Bookmarked, ForReview: r.ForReview,
		Unsymbolicated: r.Unsymbolicated,
		Overflow:       r.Overflow, FirstSeen: r.FirstSeen.Time, LastSeen: r.LastSeen.Time, FirstAppVersion: r.FirstAppVersion, LastAppVersion: r.LastAppVersion,
		RegressedAt: r.RegressedAt.Time, ResolvedAt: r.ResolvedAt.Time, TotalEvents: r.TotalEvents, Events: r.Events, Installations: r.Installations}
}

// addCounts fills each issue's Daily (one entry per day since since) and
// Hourly (the last 24 hours) from two queries.
func addCounts(ctx context.Context, q *tenantstore.Queries, orgID, appID uuid.UUID, since time.Time, verified bool, issues []Issue) error {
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
	hourStart := time.Now().UTC().Truncate(time.Hour).Add(-23 * time.Hour)
	hours, err := q.IssuesHourly(ctx, tenantstore.IssuesHourlyParams{OrgID: orgID, AppID: appID, IssueIds: ids,
		Since: pgtype.Timestamptz{Time: hourStart, Valid: true}, VerifiedOnly: verified})
	if err != nil {
		return fmt.Errorf("issue hourly: %w", err)
	}
	days := int(time.Now().UTC().Truncate(24*time.Hour).Sub(since).Hours()/24) + 1
	daily, hourly := map[uuid.UUID][]int64{}, map[uuid.UUID][]int64{}
	for _, id := range ids {
		daily[id], hourly[id] = make([]int64, days), make([]int64, 24)
	}
	for _, r := range rows {
		if d := int(r.Day.Time.Sub(since).Hours() / 24); d >= 0 && d < days {
			daily[r.IssueID][d] = r.Events
		}
	}
	for _, h := range hours {
		if i := int(h.Hour.Time.Sub(hourStart).Hours()); i >= 0 && i < 24 {
			hourly[h.IssueID][i] = h.Events
		}
	}
	for i := range issues {
		issues[i].Daily, issues[i].Hourly = daily[issues[i].ID], hourly[issues[i].ID]
	}
	return nil
}

// checkIssueFilter refuses a filter ListIssues can't apply.
func checkIssueFilter(f IssueFilter) error {
	_, err := filterQuery(f)
	return err
}

// ListIssues returns a page of an app's issues seen in the period, most recently seen first.
func (s *Service) ListIssues(ctx context.Context, a Actor, orgID, appID uuid.UUID, days int, f IssueFilter, p paging.Request) (IssuePage, error) {
	since, err := issueSince(days)
	if err != nil {
		return IssuePage{}, err
	}
	query, err := filterQuery(f)
	if err != nil {
		return IssuePage{}, err
	}
	keyset := f.Sort == "" || f.Sort == "last_seen"
	afterSeen, afterID, cursorErr := paging.TimeArgs(p.Token)
	skip := 0
	if !keyset {
		afterSeen, afterID = pgtype.Timestamptz{}, uuid.NullUUID{}
		key, _, ok, err := paging.ParseTextToken(p.Token)
		cursorErr = err
		if ok && err == nil {
			if skip, err = strconv.Atoi(key); err != nil || skip < 0 || skip > 100_000 {
				cursorErr = paging.ErrInvalid
			}
		}
	}
	size, _, err := checkPage(p, 200, cursorErr)
	if err != nil {
		return IssuePage{}, err
	}
	var out IssuePage
	err = s.as(ctx, a, orgID, needMonitoringRead, "issue.list", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.ListIssues(ctx, tenantstore.ListIssuesParams{OrgID: orgID, AppID: appID, Since: pgtype.Timestamptz{Time: since, Valid: true},
			VerifiedOnly: f.VerifiedOnly, IssueTerms: termsJSON(query.Issue), EventTerms: termsJSON(query.Event),
			Sort: f.Sort, Me: m.identityID, Skip: int32(skip), AfterSeen: afterSeen, AfterID: afterID, MaxRows: size + 1})
		if err != nil {
			return fmt.Errorf("list issues: %w", err)
		}
		rows, out.Next = paging.Trim(rows, size, func(r tenantstore.ListIssuesRow) string {
			if !keyset {
				return paging.TextToken(strconv.Itoa(skip+int(size)), uuid.Nil)
			}
			return paging.TimeToken(r.LastSeen.Time, r.ID)
		})
		for _, r := range rows {
			out.Issues = append(out.Issues, issueFromRow(r))
		}
		return addCounts(ctx, q, orgID, appID, since, f.VerifiedOnly, out.Issues)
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
	err = s.as(ctx, a, orgID, needMonitoringRead, "issue.get", func(q *tenantstore.Queries, m member) error {
		row, err := q.IssueByNumber(ctx, tenantstore.IssueByNumberParams{OrgID: orgID, AppID: appID, Number: int32(number),
			Since: pgtype.Timestamptz{Time: since, Valid: true}, VerifiedOnly: verified, Me: m.identityID})
		if errors.Is(err, pgx.ErrNoRows) {
			if into, merr := q.MergedInto(ctx, tenantstore.MergedIntoParams{OrgID: orgID, AppID: appID, Number: int32(number)}); merr == nil {
				number = int(into)
				row, err = q.IssueByNumber(ctx, tenantstore.IssueByNumberParams{OrgID: orgID, AppID: appID, Number: into,
					Since: pgtype.Timestamptz{Time: since, Valid: true}, VerifiedOnly: verified, Me: m.identityID})
			}
		}
		if err != nil {
			return notFound(err, "issue")
		}
		out = issueFromRow(tenantstore.ListIssuesRow(row))
		list := []Issue{out}
		if err := addCounts(ctx, q, orgID, appID, since, verified, list); err != nil {
			return err
		}
		out = list[0]
		vs, err := q.IssueVersions(ctx, tenantstore.IssueVersionsParams{OrgID: orgID, AppID: appID, IssueID: out.ID, Since: pgtype.Timestamptz{Time: since, Valid: true}})
		if err != nil {
			return fmt.Errorf("issue versions: %w", err)
		}
		for _, v := range vs {
			versions = append(versions, VersionCount{AppVersion: v.AppVersion, Events: v.Events, FirstSeen: v.FirstSeen.Time})
		}
		if m.actorType == "" {
			if err := q.MarkIssueSeen(ctx, tenantstore.MarkIssueSeenParams{OrgID: orgID, AppID: appID, Number: int32(number), IdentityID: m.identityID}); err != nil {
				return fmt.Errorf("mark seen: %w", err)
			}
		}
		seen, err := q.IssueSeenBy(ctx, tenantstore.IssueSeenByParams{OrgID: orgID, AppID: appID, Number: int32(number)})
		if err != nil {
			return fmt.Errorf("seen by: %w", err)
		}
		for _, v := range seen {
			out.SeenBy = append(out.SeenBy, SeenBy{IdentityID: v.IdentityID, Name: v.Name, At: v.SeenAt.Time})
		}
		return nil
	})
	return out, versions, err
}

// ListIssueEvents returns a page of an issue's kept events, newest first.
// includeUser adds user ID hashes and source lines: it needs
// monitoring.sensitive and is audited.
func (s *Service) ListIssueEvents(ctx context.Context, a Actor, orgID, appID uuid.UUID, number int, order string, p paging.Request, includeUser bool) ([]IssueEvent, string, error) {
	if order != "" && order != "latest" && order != "oldest" && order != "recommended" {
		return nil, "", fmt.Errorf("%w: order is latest, oldest or recommended", ErrInvalidArgument)
	}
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
		var rows []tenantstore.IssueEventsRow
		switch order {
		case "oldest":
			old, err := q.IssueEventsOldest(ctx, tenantstore.IssueEventsOldestParams{OrgID: orgID, AppID: appID, IssueID: issue.ID, AfterTime: afterTime, AfterID: afterID, MaxRows: size + 1})
			for _, r := range old {
				rows = append(rows, tenantstore.IssueEventsRow(r))
			}
			if err != nil {
				return fmt.Errorf("issue events: %w", err)
			}
		case "recommended":
			rec, err := q.IssueEventRecommended(ctx, tenantstore.IssueEventRecommendedParams{OrgID: orgID, AppID: appID, IssueID: issue.ID})
			for _, r := range rec {
				rows = append(rows, tenantstore.IssueEventsRow(r))
			}
			if err != nil {
				return fmt.Errorf("issue events: %w", err)
			}
		default:
			if rows, err = q.IssueEvents(ctx, tenantstore.IssueEventsParams{OrgID: orgID, AppID: appID, IssueID: issue.ID, AfterTime: afterTime, AfterID: afterID, MaxRows: size + 1}); err != nil {
				return fmt.Errorf("issue events: %w", err)
			}
		}
		rows, next = paging.Trim(rows, size, func(r tenantstore.IssueEventsRow) string { return paging.TimeToken(r.OccurredAt.Time, r.ID) })
		for _, r := range rows {
			ev := IssueEvent{ID: r.ID, Time: r.OccurredAt.Time, Platform: r.Platform, Installation: shortID(r.InstallationHash), Verified: r.Verified,
				SDK: r.SdkName + " " + r.SdkVersion, AppVersion: r.AppVersion, Channel: r.Channel.String, SessionID: r.SessionID}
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
				ev.Error.Screenshot, ev.Error.Frames, ev.Error.ViewHierarchy, ev.Error.Attachments = nil, nil, nil, nil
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
			for _, f := range out[i].Error.Attachments {
				if out[i].FileStates == nil {
					out[i].FileStates = map[uuid.UUID]string{}
				}
				out[i].FileStates[f.ID] = screenshotState(states[f.ID])
			}
		}
		return audit(ctx, q, m, "monitoring.sensitive_read", "success", "app", appID)
	})
	return out, next, err
}

// StateOptions are the conditions of a state change: resolve in the next
// release, or ignore for some hours, for some more events, or until the issue
// escalates (whichever comes first).
type StateOptions struct {
	NextRelease           bool
	IgnoreHours           int
	IgnoreEvents          int
	IgnoreUntilEscalating bool
}

// SetIssueState resolves, ignores or reopens up to 100 issues and returns how
// many changed. Members with issues.manage; recorded in the activity and audited.
func (s *Service) SetIssueState(ctx context.Context, a Actor, orgID, appID uuid.UUID, numbers []int32, state string, o StateOptions) (int, error) {
	if !slices.Contains(issueStates, state) || len(numbers) == 0 || len(numbers) > 100 {
		return 0, fmt.Errorf("%w: state must be unresolved, resolved or ignored, for 1 to 100 issues", ErrInvalidArgument)
	}
	if (o.NextRelease && state != "resolved") || (state != "ignored" && (o.IgnoreHours != 0 || o.IgnoreEvents != 0 || o.IgnoreUntilEscalating)) ||
		o.IgnoreHours < 0 || o.IgnoreHours > 24*90 || o.IgnoreEvents < 0 || o.IgnoreEvents > 1_000_000 {
		return 0, fmt.Errorf("%w: next release only when resolving; ignore conditions only when ignoring, at most 90 days or a million events", ErrInvalidArgument)
	}
	changed := 0
	err := s.as(ctx, a, orgID, needIssuesManage, "issue."+state, func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		done, err := q.SetIssueState(ctx, tenantstore.SetIssueStateParams{OrgID: orgID, AppID: appID, Numbers: numbers, State: state,
			NextRelease: o.NextRelease, IgnoreHours: int32(o.IgnoreHours), IgnoreEvents: int32(o.IgnoreEvents), IgnoreUntilEscalating: o.IgnoreUntilEscalating})
		if err != nil {
			return fmt.Errorf("set issue state: %w", err)
		}
		changed = len(done)
		if changed > 0 {
			if err := q.AddIssuesActivity(ctx, tenantstore.AddIssuesActivityParams{OrgID: orgID, AppID: appID, Numbers: done, Kind: "state",
				ActorID: m.identityID, Value: pgtype.Text{String: state, Valid: true}}); err != nil {
				return fmt.Errorf("issue activity: %w", err)
			}
		}
		return audit(ctx, q, m, "issue."+state, "success", "app", appID)
	})
	return changed, err
}

// MarkIssuesReviewed marks 1 to 100 open issues reviewed, taking them off
// "for review" until they regress. Members with issues.manage; audited.
func (s *Service) MarkIssuesReviewed(ctx context.Context, a Actor, orgID, appID uuid.UUID, numbers []int32) (int, error) {
	if len(numbers) == 0 || len(numbers) > 100 {
		return 0, fmt.Errorf("%w: mark 1 to 100 issues", ErrInvalidArgument)
	}
	marked := 0
	err := s.as(ctx, a, orgID, needIssuesManage, "issue.reviewed", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		done, err := q.MarkIssuesReviewed(ctx, tenantstore.MarkIssuesReviewedParams{OrgID: orgID, AppID: appID, Numbers: numbers})
		if err != nil {
			return fmt.Errorf("mark reviewed: %w", err)
		}
		marked = len(done)
		if marked > 0 {
			if err := q.AddIssuesActivity(ctx, tenantstore.AddIssuesActivityParams{OrgID: orgID, AppID: appID, Numbers: done, Kind: "reviewed",
				ActorID: m.identityID}); err != nil {
				return fmt.Errorf("issue activity: %w", err)
			}
		}
		return audit(ctx, q, m, "issue.reviewed", "success", "app", appID)
	})
	return marked, err
}

// SearchValue is a value an Issues query key took, with how many kept events had it.
type SearchValue struct {
	Value  string
	Events int64
}

// SuggestIssueSearch suggests up to ten values of an Issues query key that
// is checked on events (release, build, channel, device, os or a custom tag)
// from the app's newest 5,000 kept events in the period, most common first,
// each containing text. With key "" it suggests custom tag keys.
func (s *Service) SuggestIssueSearch(ctx context.Context, a Actor, orgID, appID uuid.UUID, key, text string, days int) ([]SearchValue, error) {
	since, err := issueSince(days)
	if err != nil {
		return nil, err
	}
	field, ok := eventKeys[key]
	if !ok && key != "" {
		if _, issueKey := isValues[key]; issueKey || !queryKeyPattern.MatchString(key) || slices.Contains([]string{"is", "assigned", "assigned_to", "priority", "level", "platform", "type", "message", "culprit"}, key) {
			return nil, fmt.Errorf("%w: suggestions are for release, build, channel, device, os and custom tags", ErrInvalidArgument)
		}
		field = "tag:" + key
	}
	pattern := "%"
	if strings.TrimSpace(text) != "" {
		if pattern, err = paging.Pattern(text); err != nil || utf8.RuneCountInString(text) > 64 {
			return nil, fmt.Errorf("%w: text is at most 64 characters", ErrInvalidArgument)
		}
	}
	var out []SearchValue
	err = s.as(ctx, a, orgID, needMonitoringRead, "issue.search_values", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.IssueSearchValues(ctx, tenantstore.IssueSearchValuesParams{OrgID: orgID, AppID: appID,
			Since: pgtype.Timestamptz{Time: since, Valid: true}, Field: field, Prefix: pattern})
		if err != nil {
			return fmt.Errorf("issue search values: %w", err)
		}
		for _, r := range rows {
			out = append(out, SearchValue{Value: r.Value, Events: r.Events})
		}
		return nil
	})
	return out, err
}

// SetIssuePriority sets an issue's priority (high, medium or low). Members
// with issues.manage; audited.
func (s *Service) SetIssuePriority(ctx context.Context, a Actor, orgID, appID uuid.UUID, number int32, priority string) error {
	if !slices.Contains(issuePriorities, priority) || number < 1 {
		return fmt.Errorf("%w: priority must be high, medium or low", ErrInvalidArgument)
	}
	return s.as(ctx, a, orgID, needIssuesManage, "issue.priority", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		n, err := q.SetIssuePriority(ctx, tenantstore.SetIssuePriorityParams{OrgID: orgID, AppID: appID, Number: number, Priority: priority})
		if err != nil {
			return fmt.Errorf("set issue priority: %w", err)
		}
		if n == 0 {
			return fmt.Errorf("%w: issue", ErrNotFound)
		}
		if _, err := q.AddIssueActivity(ctx, tenantstore.AddIssueActivityParams{OrgID: orgID, AppID: appID, Number: number, Kind: "priority",
			ActorID: m.identityID, Value: pgtype.Text{String: priority, Valid: true}}); err != nil {
			return fmt.Errorf("issue activity: %w", err)
		}
		return audit(ctx, q, m, "issue.priority_"+priority, "success", "app", appID)
	})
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
