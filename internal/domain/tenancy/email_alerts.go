package tenancy

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/domain/webhooks"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// EmailAlertChoice is a member's email alerts in one organization: what they
// get and what their role lets them choose, both in webhooks.EmailTypes order.
type EmailAlertChoice struct {
	EventTypes []string
	Available  []string
}

// EmailAlerts returns the caller's own email alert choice. Any member.
func (s *Service) EmailAlerts(ctx context.Context, identityID, orgID uuid.UUID) (EmailAlertChoice, error) {
	var out EmailAlertChoice
	err := s.withMember(ctx, identityID, orgID, authz.OrgRead, "email_alerts.get", func(q *tenantstore.Queries, m member) error {
		types, err := q.GetEmailAlerts(ctx, tenantstore.GetEmailAlertsParams{OrgID: orgID, IdentityID: identityID})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("get email alerts: %w", err)
		}
		out = EmailAlertChoice{Available: emailTypesFor(m.role)}
		for _, t := range out.Available {
			if slices.Contains(types, t) {
				out.EventTypes = append(out.EventTypes, t)
			}
		}
		return nil
	})
	return out, err
}

// SetEmailAlerts replaces the caller's own email alert choice; an empty list
// turns them all off. Only types the caller's role may see. Audited.
func (s *Service) SetEmailAlerts(ctx context.Context, identityID, orgID uuid.UUID, eventTypes []string) error {
	return s.withMember(ctx, identityID, orgID, authz.OrgRead, "email_alerts.set", func(q *tenantstore.Queries, m member) error {
		allowed := emailTypesFor(m.role)
		for _, t := range eventTypes {
			if !slices.Contains(allowed, t) {
				return fmt.Errorf("%w: you can't get email for %s", ErrInvalidArgument, t)
			}
		}
		var err error
		if len(eventTypes) == 0 {
			err = q.DeleteEmailAlerts(ctx, tenantstore.DeleteEmailAlertsParams{OrgID: orgID, IdentityID: identityID})
		} else {
			types, _ := webhooks.EventTypes(eventTypes)
			err = q.SetEmailAlerts(ctx, tenantstore.SetEmailAlertsParams{OrgID: orgID, IdentityID: identityID, EventTypes: types})
		}
		if err != nil {
			return fmt.Errorf("set email alerts: %w", err)
		}
		return audit(ctx, q, m, "email_alerts.set", "success", "", uuid.Nil)
	})
}

// emailTypesFor lists the email types role may receive.
func emailTypesFor(role authz.Role) []string {
	var out []string
	for _, t := range webhooks.EmailTypes {
		if role.Can(webhooks.ReadPermission(t)) {
			out = append(out, t)
		}
	}
	return out
}
