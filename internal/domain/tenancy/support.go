package tenancy

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// MaxSupportHours is the longest an owner can give support access for (ADR-0020).
const MaxSupportHours = 72

// SupportGrant is a support access request or grant as the organization sees it.
type SupportGrant struct {
	ID                 uuid.UUID
	StaffName, Purpose string
	Status             string // requested, active, expired, declined or revoked
	RequestedAt        time.Time
	ExpiresAt          time.Time // zero until approved
}

// SupportGrants lists one page of the organization's support requests and
// grants, newest first (owners, admins), and the token for the next page.
func (s *Service) SupportGrants(ctx context.Context, identityID, orgID uuid.UUID, p paging.Request) ([]SupportGrant, string, error) {
	bt, bid, err := paging.TimeArgs(p.Token)
	limit, search, err := checkPage(p, 200, err)
	if err != nil {
		return nil, "", err
	}
	var out []SupportGrant
	var next string
	err = s.withMember(ctx, identityID, orgID, authz.SupportGrants, "support.list", func(q *tenantstore.Queries, _ member) error {
		rows, err := q.ListSupportGrants(ctx, tenantstore.ListSupportGrantsParams{OrgID: orgID, BeforeTime: bt, BeforeID: bid, Search: search, MaxRows: limit + 1})
		if err != nil {
			return fmt.Errorf("list support grants: %w", err)
		}
		rows, next = paging.Trim(rows, limit, func(r tenantstore.ListSupportGrantsRow) string { return paging.TimeToken(r.RequestedAt.Time, r.ID) })
		for _, r := range rows {
			status := r.Status
			if status == "active" && !r.ExpiresAt.Time.After(time.Now()) {
				status = "expired"
			}
			out = append(out, SupportGrant{ID: r.ID, StaffName: r.StaffName, Purpose: r.Purpose, Status: status, RequestedAt: r.RequestedAt.Time, ExpiresAt: r.ExpiresAt.Time})
		}
		return nil
	})
	return out, next, err
}

// ApproveSupportGrant gives the requester read access for hours (1 to 72).
// Owners only, after a sign-in within StepUpWindow.
func (s *Service) ApproveSupportGrant(ctx context.Context, identityID uuid.UUID, authTime time.Time, orgID, grantID uuid.UUID, hours int) error {
	if hours < 1 || hours > MaxSupportHours {
		return fmt.Errorf("%w: access lasts 1 to %d hours", ErrInvalidArgument, MaxSupportHours)
	}
	return s.decideSupport(ctx, identityID, authTime, orgID, grantID, "support.approve", func(q *tenantstore.Queries, by uuid.NullUUID) (int64, error) {
		return q.ApproveSupportGrant(ctx, tenantstore.ApproveSupportGrantParams{OrgID: orgID, ID: grantID, DecidedBy: by, Hours: int32(hours)})
	})
}

// DeclineSupportGrant refuses a request. Owners only, after a recent sign-in.
func (s *Service) DeclineSupportGrant(ctx context.Context, identityID uuid.UUID, authTime time.Time, orgID, grantID uuid.UUID) error {
	return s.decideSupport(ctx, identityID, authTime, orgID, grantID, "support.decline", func(q *tenantstore.Queries, by uuid.NullUUID) (int64, error) {
		return q.DeclineSupportGrant(ctx, tenantstore.DeclineSupportGrantParams{OrgID: orgID, ID: grantID, DecidedBy: by})
	})
}

// RevokeSupportGrant ends an active grant now (owners, admins). Revoking an
// expired or already ended grant is NotFound.
func (s *Service) RevokeSupportGrant(ctx context.Context, identityID, orgID, grantID uuid.UUID) error {
	return s.withMember(ctx, identityID, orgID, authz.SupportGrants, "support.revoke", func(q *tenantstore.Queries, m member) error {
		n, err := q.RevokeSupportGrant(ctx, tenantstore.RevokeSupportGrantParams{OrgID: orgID, ID: grantID, RevokedBy: uuid.NullUUID{UUID: identityID, Valid: true}})
		if err != nil {
			return fmt.Errorf("revoke support grant: %w", err)
		}
		if n != 1 {
			return ErrNotFound
		}
		return audit(ctx, q, m, "support.revoke", "success", "support_grant", grantID)
	})
}

func (s *Service) decideSupport(ctx context.Context, identityID uuid.UUID, authTime time.Time, orgID, grantID uuid.UUID, action string,
	decide func(*tenantstore.Queries, uuid.NullUUID) (int64, error)) error {
	return s.withMember(ctx, identityID, orgID, authz.SupportGrants, action, func(q *tenantstore.Queries, m member) error {
		if m.role != authz.Owner {
			return ErrPermissionDenied
		}
		if authTime.IsZero() || time.Since(authTime) > StepUpWindow {
			return ErrStepUpRequired
		}
		n, err := decide(q, uuid.NullUUID{UUID: identityID, Valid: true})
		if err != nil {
			return fmt.Errorf("%s: %w", action, err)
		}
		if n != 1 {
			return ErrNotFound
		}
		return audit(ctx, q, m, action, "success", "support_grant", grantID)
	})
}
