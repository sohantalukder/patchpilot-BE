package tenancy

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// ErrSubscriptionActive means the organization still pays; the owner cancels it in Billing before deleting.
var ErrSubscriptionActive = errors.New("cancel the subscription in Billing before deleting the organization")

// DeleteOrganization schedules an organization's purge 30 days ahead and locks
// it meanwhile (ADR-0038). Owners only, naming the organization exactly; a
// subscription that isn't canceled blocks it. No fresh sign-in is asked: the
// typed name and the 30 days to restore are the safeguard (founder, 2026-12-30).
func (s *Service) DeleteOrganization(ctx context.Context, identityID, orgID uuid.UUID, confirmName string) (time.Time, error) {
	var out time.Time
	err := s.withMember(ctx, identityID, orgID, authz.OrgUpdate, "organization.delete_requested", func(q *tenantstore.Queries, m member) error {
		if m.role != authz.Owner {
			return ErrPermissionDenied
		}
		org, err := q.GetOrganization(ctx, orgID)
		if err != nil {
			return notFound(err, "get organization")
		}
		if confirmName != org.Name {
			return fmt.Errorf("%w: type the organization's name exactly to confirm", ErrInvalidArgument)
		}
		paying, err := q.SubscriptionBlocksDeletion(ctx, orgID)
		if err != nil {
			return fmt.Errorf("check subscription: %w", err)
		}
		if paying {
			return ErrSubscriptionActive
		}
		row, err := q.ScheduleOrganizationDeletion(ctx, orgID)
		if err != nil {
			return notFound(err, "schedule deletion")
		}
		if err := q.RecordOrganizationDeletion(ctx, tenantstore.RecordOrganizationDeletionParams{OrgID: orgID, Name: row.Name, RequestedBy: identityID, DeleteAfter: row.DeleteAfter}); err != nil {
			return fmt.Errorf("record deletion: %w", err)
		}
		out = row.DeleteAfter.Time
		return audit(ctx, q, m, "organization.delete_requested", "success", "organization", orgID)
	})
	return out, err
}

// RestoreOrganization cancels a scheduled purge before it runs (owners only).
// It reaches the organization although the usual gate hides it while the
// purge is pending.
func (s *Service) RestoreOrganization(ctx context.Context, identityID, orgID uuid.UUID) error {
	if identityID == uuid.Nil {
		return ErrNotFound
	}
	return s.inTx(ctx, identityID, func(q *tenantstore.Queries) error {
		row, err := q.GetMembership(ctx, tenantstore.GetMembershipParams{OrgID: orgID, IdentityID: identityID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && (!row.DeleteAfter.Valid || authz.Role(row.Role) != authz.Owner)) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get membership: %w", err)
		}
		if err := set(ctx, q, "app.org_id", orgID.String()); err != nil {
			return err
		}
		n, err := q.RestoreOrganization(ctx, orgID)
		if err != nil {
			return fmt.Errorf("restore organization: %w", err)
		}
		if n != 1 {
			return ErrNotFound
		}
		if err := q.RecordOrganizationRestore(ctx, tenantstore.RecordOrganizationRestoreParams{OrgID: orgID, RestoredBy: uuid.NullUUID{UUID: identityID, Valid: true}}); err != nil {
			return fmt.Errorf("record restore: %w", err)
		}
		return audit(ctx, q, member{identityID: identityID, orgID: orgID, role: authz.Owner}, "organization.restored", "success", "organization", orgID)
	})
}
