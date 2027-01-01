package tenancy

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// Feedback is what a user wrote in the app (ADR-0057), with the issue of the error it is about when known.
type Feedback struct {
	ID                             uuid.UUID
	At                             time.Time
	Platform, AppVersion, AppBuild string
	Message                        string
	// Name and Email are set only for callers who may read sensitive monitoring data and asked for it.
	Name, Email string
	Status      string
	ResolvedAt  time.Time
	IssueNumber int32
	IssueType   string
}

// ListFeedback returns an app's feedback, newest first, at most 100: with status "open" or "resolved" (or any, with
// ""), and with an issue number only what was sent about that issue. Contact details need monitoring.sensitive and
// are audited.
func (s *Service) ListFeedback(ctx context.Context, a Actor, orgID, appID uuid.UUID, status string, issue int32, includeContact bool) ([]Feedback, error) {
	if status != "" && status != "open" && status != "resolved" {
		return nil, fmt.Errorf("%w: status is open, resolved or empty", ErrInvalidArgument)
	}
	n, action := needMonitoringRead, "monitoring.feedback"
	if includeContact {
		n, action = needMonitoringSecret, "monitoring.sensitive_read"
	}
	var out []Feedback
	err := s.as(ctx, a, orgID, n, action, func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.ListFeedback(ctx, tenantstore.ListFeedbackParams{OrgID: orgID, AppID: appID, Status: status, IssueNumber: issue})
		if err != nil {
			return fmt.Errorf("feedback: %w", err)
		}
		for _, r := range rows {
			f := Feedback{ID: r.ID, At: r.OccurredAt.Time, Platform: r.Platform, AppVersion: r.AppVersion, AppBuild: r.AppBuild, Message: r.Message,
				Status: r.Status, ResolvedAt: r.ResolvedAt.Time, IssueNumber: r.IssueNumber, IssueType: r.IssueType}
			if includeContact {
				f.Name, f.Email = r.Name, r.Email
			}
			out = append(out, f)
		}
		if includeContact {
			return audit(ctx, q, m, "monitoring.sensitive_read", "success", "app", appID)
		}
		return nil
	})
	return out, err
}

// SetFeedbackStatus marks feedback resolved or open again. Members who triage issues; audited.
func (s *Service) SetFeedbackStatus(ctx context.Context, a Actor, orgID, appID, id uuid.UUID, status string) error {
	if status != "open" && status != "resolved" {
		return fmt.Errorf("%w: status is open or resolved", ErrInvalidArgument)
	}
	return s.as(ctx, a, orgID, needIssuesManage, "monitoring.feedback_status", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		n, err := q.SetFeedbackStatus(ctx, tenantstore.SetFeedbackStatusParams{OrgID: orgID, AppID: appID, ID: id, Status: status, ActorID: m.identityID})
		if err != nil {
			return fmt.Errorf("feedback status: %w", err)
		}
		if n == 0 {
			return fmt.Errorf("%w: feedback", ErrNotFound)
		}
		return audit(ctx, q, m, "monitoring.feedback_status", "success", "app", appID)
	})
}
