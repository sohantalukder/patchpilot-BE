package tenancy

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// IssueActivity is one entry of an issue's history: a comment, or a change
// of state, priority or assignee with the new value.
type IssueActivity struct {
	ID   uuid.UUID
	Kind string
	// ActorID is uuid.Nil for an assignment by ownership rules (ADR-0052 §4).
	ActorID   uuid.UUID
	ActorName string
	// Value is the new state or priority, or the assigned member's identity ID ("" for nobody).
	Value, ValueName, Body string
	CreatedAt              time.Time
}

// maxCommentLen is a comment's longest length in characters.
const maxCommentLen = 4000

// SetIssueAssignee assigns 1 to 100 issues to a member of the organization,
// or to nobody with uuid.Nil, and returns how many changed. Members with
// issues.manage; recorded in the activity and audited.
func (s *Service) SetIssueAssignee(ctx context.Context, a Actor, orgID, appID uuid.UUID, numbers []int32, assignee uuid.UUID) (int, error) {
	if len(numbers) == 0 || len(numbers) > 100 {
		return 0, fmt.Errorf("%w: 1 to 100 issue numbers", ErrInvalidArgument)
	}
	changed := 0
	err := s.as(ctx, a, orgID, needIssuesManage, "issue.assign", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		done, err := q.SetIssueAssignee(ctx, tenantstore.SetIssueAssigneeParams{OrgID: orgID, AppID: appID, Numbers: numbers,
			AssigneeID: uuid.NullUUID{UUID: assignee, Valid: assignee != uuid.Nil}})
		var pgErr *pgconn.PgError
		switch {
		case errors.As(err, &pgErr) && pgErr.Code == "23503":
			return fmt.Errorf("%w: the assignee must be a member of the organization", ErrInvalidArgument)
		case err != nil:
			return fmt.Errorf("assign issues: %w", err)
		}
		changed = len(done)
		if changed == 0 {
			return nil
		}
		value := pgtype.Text{}
		if assignee != uuid.Nil {
			value = pgtype.Text{String: assignee.String(), Valid: true}
		}
		if err := q.AddIssuesActivity(ctx, tenantstore.AddIssuesActivityParams{OrgID: orgID, AppID: appID, Numbers: done, Kind: "assignee",
			ActorID: m.identityID, Value: value}); err != nil {
			return fmt.Errorf("issue activity: %w", err)
		}
		return audit(ctx, q, m, "issue.assign", "success", "app", appID)
	})
	return changed, err
}

// AddIssueComment adds a comment to an issue. Any member who can read
// monitoring may comment; comments are plain text, 1 to 4,000 characters.
func (s *Service) AddIssueComment(ctx context.Context, a Actor, orgID, appID uuid.UUID, number int32, body string) (IssueActivity, error) {
	body = strings.TrimSpace(body)
	if n := utf8.RuneCountInString(body); n < 1 || n > maxCommentLen || !utf8.ValidString(body) || number < 1 {
		return IssueActivity{}, fmt.Errorf("%w: a comment is 1 to %d characters", ErrInvalidArgument, maxCommentLen)
	}
	var out IssueActivity
	err := s.as(ctx, a, orgID, needMonitoringRead, "issue.comment", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		row, err := q.AddIssueActivity(ctx, tenantstore.AddIssueActivityParams{OrgID: orgID, AppID: appID, Number: number, Kind: "comment",
			ActorID: m.identityID, Body: pgtype.Text{String: body, Valid: true}})
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: issue", ErrNotFound)
		}
		if err != nil {
			return fmt.Errorf("add comment: %w", err)
		}
		out = IssueActivity{ID: row.ID, Kind: "comment", ActorID: m.identityID, Body: body, CreatedAt: row.CreatedAt.Time}
		return nil
	})
	return out, err
}

// DeleteIssueComment deletes a comment its author wrote.
func (s *Service) DeleteIssueComment(ctx context.Context, a Actor, orgID, appID, id uuid.UUID) error {
	return s.as(ctx, a, orgID, needMonitoringRead, "issue.comment_delete", func(q *tenantstore.Queries, m member) error {
		n, err := q.DeleteIssueComment(ctx, tenantstore.DeleteIssueCommentParams{OrgID: orgID, AppID: appID, ID: id, ActorID: m.identityID})
		if err != nil {
			return fmt.Errorf("delete comment: %w", err)
		}
		if n == 0 {
			return fmt.Errorf("%w: no comment of yours with this ID", ErrNotFound)
		}
		return nil
	})
}

// ListIssueActivity returns an issue's comments and changes, oldest first, at most 500.
func (s *Service) ListIssueActivity(ctx context.Context, a Actor, orgID, appID uuid.UUID, number int32) ([]IssueActivity, error) {
	var out []IssueActivity
	err := s.as(ctx, a, orgID, needMonitoringRead, "issue.activity", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.IssueActivity(ctx, tenantstore.IssueActivityParams{OrgID: orgID, AppID: appID, Number: number})
		if err != nil {
			return fmt.Errorf("issue activity: %w", err)
		}
		for _, r := range rows {
			out = append(out, IssueActivity{ID: r.ID, Kind: r.Kind, ActorID: r.ActorID.UUID, ActorName: r.ActorName, Value: r.Value.String,
				ValueName: r.ValueName, Body: r.Body.String, CreatedAt: r.CreatedAt.Time})
		}
		return nil
	})
	return out, err
}

// TagCount is one value of one dimension over an issue's kept events: how
// many events had it, and how many had the dimension at all.
type TagCount struct {
	Key, Value    string
	Events, Total int64
}

// ListIssueTags returns the top five values of each dimension (app version
// and build, OS version, device, channel, platform, custom tags) over the
// issue's kept events in the period.
func (s *Service) ListIssueTags(ctx context.Context, a Actor, orgID, appID uuid.UUID, number int32, days int) ([]TagCount, error) {
	since, err := issueSince(days)
	if err != nil {
		return nil, err
	}
	var out []TagCount
	err = s.as(ctx, a, orgID, needMonitoringRead, "issue.tags", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.IssueTagValues(ctx, tenantstore.IssueTagValuesParams{OrgID: orgID, AppID: appID, Number: number, Since: pgtype.Timestamptz{Time: since, Valid: true}})
		if err != nil {
			return fmt.Errorf("issue tags: %w", err)
		}
		for _, r := range rows {
			out = append(out, TagCount{Key: r.Key, Value: r.Value, Events: r.Events, Total: r.Total})
		}
		return nil
	})
	return out, err
}

// MergeIssues merges 1 to 100 issues into the target issue: their grouping
// hashes, kept events, counts, installations and activity move to it, and
// their numbers lead to it from then on. The overflow issue can't take part.
// Members with issues.manage; recorded in the activity and audited.
func (s *Service) MergeIssues(ctx context.Context, a Actor, orgID, appID uuid.UUID, target int32, sources []int32) (int, error) {
	if target < 1 || len(sources) == 0 || len(sources) > 100 {
		return 0, fmt.Errorf("%w: a target and 1 to 100 issues to merge into it", ErrInvalidArgument)
	}
	merged := 0
	err := s.as(ctx, a, orgID, needIssuesManage, "issue.merge", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		n, err := q.MergeIssues(ctx, tenantstore.MergeIssuesParams{OrgID: orgID, AppID: appID, Target: target, Sources: sources, ActorID: m.identityID})
		if err != nil {
			return fmt.Errorf("merge issues: %w", err)
		}
		if merged = int(n); merged == 0 {
			return fmt.Errorf("%w: no issues to merge into #%d", ErrNotFound, target)
		}
		return audit(ctx, q, m, "issue.merge", "success", "app", appID)
	})
	return merged, err
}

// SimilarIssue is another issue with the same type and the same culprit or message.
type SimilarIssue struct {
	Number                        int32
	Type, Message, Culprit, State string
	Events                        int64
	LastSeen                      time.Time
	SameCulprit, SameMessage      bool
}

// SimilarIssues returns up to ten issues that look like the numbered one, to merge or to compare.
// shortcut: same type and the same culprit or message, not a learned similarity; revisit with S12's model.
func (s *Service) SimilarIssues(ctx context.Context, a Actor, orgID, appID uuid.UUID, number int32) ([]SimilarIssue, error) {
	var out []SimilarIssue
	err := s.as(ctx, a, orgID, needMonitoringRead, "issue.similar", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.SimilarIssues(ctx, tenantstore.SimilarIssuesParams{OrgID: orgID, AppID: appID, Number: number})
		if err != nil {
			return fmt.Errorf("similar issues: %w", err)
		}
		for _, r := range rows {
			out = append(out, SimilarIssue{Number: r.Number, Type: r.Type, Message: r.Message, Culprit: r.Culprit, State: r.State, Events: r.Events,
				LastSeen: r.LastSeen.Time, SameCulprit: r.SameCulprit, SameMessage: r.SameMessage})
		}
		return nil
	})
	return out, err
}
