package tenancy

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// ListMembers returns one page of the organization's members by name (display
// name, else email) and the token for the next page ("" at the end).
func (s *Service) ListMembers(ctx context.Context, identityID, orgID uuid.UUID, p paging.Request) ([]Member, string, error) {
	ak, aid, err := paging.TextArgs(p.Token)
	limit, search, err := checkPage(p, 200, err)
	if err != nil {
		return nil, "", err
	}
	var out []Member
	var next string
	err = s.withMember(ctx, identityID, orgID, authz.MembersRead, "member.list", func(q *tenantstore.Queries, _ member) error {
		rows, err := q.ListMembers(ctx, tenantstore.ListMembersParams{OrgID: orgID, AfterKey: ak, AfterID: aid, Search: search, MaxRows: limit + 1})
		if err != nil {
			return fmt.Errorf("list members: %w", err)
		}
		rows, next = paging.Trim(rows, limit, func(r tenantstore.ListMembersRow) string { return paging.TextToken(r.SortKey, r.ID) })
		for _, r := range rows {
			out = append(out, Member{ID: r.ID, IdentityID: r.IdentityID, Role: authz.Role(r.Role), Email: r.Email, DisplayName: r.DisplayName, JoinedAt: r.CreatedAt.Time})
		}
		return nil
	})
	return out, next, err
}

// ChangeMemberRole sets another member's role. Only owners give or take the
// owner role, and the last owner cannot be demoted.
func (s *Service) ChangeMemberRole(ctx context.Context, identityID, orgID, memberID uuid.UUID, role string) error {
	newRole, err := authz.ParseRole(role)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidArgument, err)
	}
	return s.withMember(ctx, identityID, orgID, authz.MembersManage, "member.role_change", func(q *tenantstore.Queries, m member) error {
		target, err := lockedTarget(ctx, q, orgID, memberID)
		if err != nil {
			return err
		}
		if !m.role.CanAssign(target.role) || !m.role.CanAssign(newRole) {
			return ErrPermissionDenied
		}
		if target.role == authz.Approver && newRole != authz.Approver {
			if err := allowSeat(ctx, q, orgID, newRole, true); err != nil {
				return err
			}
		}
		if target.role == authz.Owner && newRole != authz.Owner {
			if err := keepAnOwner(ctx, q, orgID); err != nil {
				return err
			}
		}
		if err := q.UpdateMemberRole(ctx, tenantstore.UpdateMemberRoleParams{OrgID: orgID, MemberID: memberID, Role: string(newRole)}); err != nil {
			return fmt.Errorf("update member role: %w", err)
		}
		return audit(ctx, q, m, "member.role_change", "success", "membership", memberID)
	})
}

// RemoveMember removes a membership. Any member may leave; removing someone
// else needs members.manage and the right to assign their role. The last
// owner cannot leave or be removed.
func (s *Service) RemoveMember(ctx context.Context, identityID, orgID, memberID uuid.UUID) error {
	return s.withMember(ctx, identityID, orgID, authz.OrgRead, "member.remove", func(q *tenantstore.Queries, m member) error {
		target, err := lockedTarget(ctx, q, orgID, memberID)
		if err != nil {
			return err
		}
		if target.identityID != identityID && !m.role.CanAssign(target.role) {
			return ErrPermissionDenied
		}
		if target.role == authz.Owner {
			if err := keepAnOwner(ctx, q, orgID); err != nil {
				return err
			}
		}
		if err := q.DeleteMember(ctx, tenantstore.DeleteMemberParams{OrgID: orgID, MemberID: memberID}); err != nil {
			return fmt.Errorf("delete member: %w", err)
		}
		return audit(ctx, q, m, "member.remove", "success", "membership", memberID)
	})
}

type targetMember struct {
	identityID uuid.UUID
	role       authz.Role
}

// lockedTarget locks the organization (serializing membership changes, so two
// owners cannot demote each other at once) and loads the target membership.
func lockedTarget(ctx context.Context, q *tenantstore.Queries, orgID, memberID uuid.UUID) (targetMember, error) {
	if _, err := q.LockOrganization(ctx, orgID); err != nil {
		return targetMember{}, notFound(err, "lock organization")
	}
	row, err := q.GetMember(ctx, tenantstore.GetMemberParams{OrgID: orgID, MemberID: memberID})
	if err != nil {
		return targetMember{}, notFound(err, "get member")
	}
	return targetMember{identityID: row.IdentityID, role: authz.Role(row.Role)}, nil
}

func keepAnOwner(ctx context.Context, q *tenantstore.Queries, orgID uuid.UUID) error {
	n, err := q.CountOwners(ctx, orgID)
	if err != nil {
		return fmt.Errorf("count owners: %w", err)
	}
	if n <= 1 {
		return ErrFinalOwner
	}
	return nil
}
