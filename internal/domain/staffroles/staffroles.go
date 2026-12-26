// Package staffroles holds staff roles (ADR-0003): support, billing,
// operations, security and staff_admin. Only a staff_admin grants or revokes
// roles, never their own (so a staff_admin always remains). Every
// change and every refused attempt is written to staff.audit_events. No staff
// role gives access to customer data or lets staff act as a customer.
package staffroles

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/notify"
	"github.com/sohantalukder/patchpilot/internal/platform/objstore"
	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/store/staffstore"
)

// Role is a staff role.
type Role string

const (
	Support    Role = "support"
	Billing    Role = "billing"
	Operations Role = "operations"
	Security   Role = "security"
	StaffAdmin Role = "staff_admin"
)

// Errors returned to transports; their text is safe to show.
var (
	ErrPermissionDenied = errors.New("your staff roles do not allow this")
	ErrNotFound         = errors.New("not found")
	ErrInvalidArgument  = errors.New("invalid argument")
	ErrSelfChange       = errors.New("staff cannot change their own roles")
	ErrSelfApproval     = errors.New("someone other than the proposer must approve a plan version")
	// ErrReauthRequired asks the caller to sign in again (login with reauth=true).
	ErrReauthRequired = errors.New("sign in again to confirm this change")
)

// ParseRole accepts only known staff roles.
func ParseRole(s string) (Role, error) {
	switch r := Role(s); r {
	case Support, Billing, Operations, Security, StaffAdmin:
		return r, nil
	}
	return "", fmt.Errorf("%w: unknown staff role %q", ErrInvalidArgument, s)
}

// StaffMember is a staff identity and its roles.
type StaffMember struct {
	ID          uuid.UUID
	Email       string
	DisplayName string
	LastLoginAt time.Time
	Roles       []Role
}

// Service reads and changes staff roles as the admin API role.
type Service struct {
	pool  *pgxpool.Pool
	files *objstore.Store
	mail  notify.Mailer
}

// NewService uses pool, which must connect as pp_admin_api.
func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// Roles returns a staff identity's roles.
func (s *Service) Roles(ctx context.Context, identityID uuid.UUID) ([]Role, error) {
	rows, err := staffstore.New(s.pool).ListStaffRoles(ctx, identityID)
	if err != nil {
		return nil, fmt.Errorf("list staff roles: %w", err)
	}
	out := make([]Role, 0, len(rows))
	for _, r := range rows {
		out = append(out, Role(r))
	}
	return out, nil
}

// ListStaff lists one page of staff identities and roles by email (staff_admin
// only), and the token for the next page ("" at the end).
func (s *Service) ListStaff(ctx context.Context, actor uuid.UUID, p paging.Request) ([]StaffMember, string, error) {
	ak, aid, err := paging.TextArgs(p.Token)
	limit, search, err := checkPage(p, 200, err)
	if err != nil {
		return nil, "", err
	}
	var out []StaffMember
	var next string
	err = s.asStaffAdmin(ctx, actor, "staff.list", uuid.Nil, func(q *staffstore.Queries) error {
		rows, err := q.ListStaffMembers(ctx, staffstore.ListStaffMembersParams{AfterKey: ak, AfterID: aid, Search: search, MaxRows: limit + 1})
		if err != nil {
			return fmt.Errorf("list staff: %w", err)
		}
		rows, next = paging.Trim(rows, limit, func(r staffstore.ListStaffMembersRow) string { return paging.TextToken(r.Email, r.ID) })
		for _, r := range rows {
			m := StaffMember{ID: r.ID, Email: r.Email, DisplayName: r.DisplayName, LastLoginAt: r.LastLoginAt.Time}
			for _, role := range r.Roles {
				m.Roles = append(m.Roles, Role(role))
			}
			out = append(out, m)
		}
		return nil
	})
	return out, next, err
}

// StepUpWindow is how recent the actor's IdP authentication must be for a
// role change (plan P2: step-up foundation).
const StepUpWindow = 10 * time.Minute

// Grant gives target a role (staff_admin only, never to themselves). authTime
// is when the actor last authenticated at the IdP.
func (s *Service) Grant(ctx context.Context, actor uuid.UUID, authTime time.Time, target uuid.UUID, role string) error {
	r, err := ParseRole(role)
	if err != nil {
		return err
	}
	if err := s.requireRecentAuth(ctx, actor, authTime, "staff_role.grant", target); err != nil {
		return err
	}
	return s.asStaffAdmin(ctx, actor, "staff_role.grant", target, func(q *staffstore.Queries) error {
		if err := changeable(ctx, q, actor, target); err != nil {
			return err
		}
		for _, role := range impliedRoles(r) {
			n, err := q.GrantStaffRole(ctx, staffstore.GrantStaffRoleParams{IdentityID: target, Role: string(role), GrantedBy: uuid.NullUUID{UUID: actor, Valid: true}})
			if err != nil {
				return fmt.Errorf("grant staff role: %w", err)
			}
			if n == 0 && role != r {
				continue
			}
			if err := audit(ctx, q, actor, "staff_role.grant", "success", target); err != nil {
				return err
			}
		}
		return nil
	})
}

// impliedRoles is r plus, for staff_admin, every other role (founder decision
// 2026-12-26): each is a real, audited, revocable grant, so the per-role checks
// stay the only authorization.
func impliedRoles(r Role) []Role {
	if r == StaffAdmin {
		return []Role{StaffAdmin, Support, Billing, Operations, Security}
	}
	return []Role{r}
}

// Revoke removes a role from target (staff_admin only, never their own). The
// last staff_admin can therefore never be removed: only another staff_admin
// can revoke the role.
func (s *Service) Revoke(ctx context.Context, actor uuid.UUID, authTime time.Time, target uuid.UUID, role string) error {
	r, err := ParseRole(role)
	if err != nil {
		return err
	}
	if err := s.requireRecentAuth(ctx, actor, authTime, "staff_role.revoke", target); err != nil {
		return err
	}
	return s.asStaffAdmin(ctx, actor, "staff_role.revoke", target, func(q *staffstore.Queries) error {
		if err := changeable(ctx, q, actor, target); err != nil {
			return err
		}
		n, err := q.RevokeStaffRole(ctx, staffstore.RevokeStaffRoleParams{IdentityID: target, Role: string(r)})
		if err != nil {
			return fmt.Errorf("revoke staff role: %w", err)
		}
		if n == 0 {
			return ErrNotFound
		}
		return audit(ctx, q, actor, "staff_role.revoke", "success", target)
	})
}

// EndSessions ends every session of another staff identity (kill switch). Like
// a role change it needs staff_admin and a recent sign-in, and is audited.
func (s *Service) EndSessions(ctx context.Context, actor uuid.UUID, authTime time.Time, target uuid.UUID) error {
	const action = "staff_session.end_all"
	if err := s.requireRecentAuth(ctx, actor, authTime, action, target); err != nil {
		return err
	}
	return s.asStaffAdmin(ctx, actor, action, target, func(q *staffstore.Queries) error {
		if err := changeable(ctx, q, actor, target); err != nil {
			return err
		}
		if err := q.RevokeIdentitySessions(ctx, target); err != nil {
			return fmt.Errorf("revoke staff sessions: %w", err)
		}
		return audit(ctx, q, actor, action, "success", target)
	})
}

// asStaffAdmin runs fn in a transaction if actor holds staff_admin. A refusal
// is audited in its own transaction. Role changes are serialized by a
// transaction-scoped advisory lock, so two admins cannot remove each other at once.
func (s *Service) asStaffAdmin(ctx context.Context, actor uuid.UUID, action string, target uuid.UUID, fn func(q *staffstore.Queries) error) error {
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext('staff.role_assignments'))"); err != nil {
			return fmt.Errorf("lock staff roles: %w", err)
		}
		q := staffstore.New(tx)
		roles, err := q.ListStaffRoles(ctx, actor)
		if err != nil {
			return fmt.Errorf("list staff roles: %w", err)
		}
		if !slices.Contains(roles, string(StaffAdmin)) {
			return ErrPermissionDenied
		}
		return fn(q)
	})
	if errors.Is(err, ErrPermissionDenied) {
		if aerr := audit(ctx, staffstore.New(s.pool), actor, action, "denied", target); aerr != nil {
			return errors.Join(err, aerr)
		}
	}
	return err
}

// requireRecentAuth refuses (and audits) a change when the actor's IdP
// authentication is unknown or older than StepUpWindow.
func (s *Service) requireRecentAuth(ctx context.Context, actor uuid.UUID, authTime time.Time, action string, target uuid.UUID) error {
	if !authTime.IsZero() && time.Since(authTime) <= StepUpWindow {
		return nil
	}
	if err := audit(ctx, staffstore.New(s.pool), actor, action, "denied", target); err != nil {
		return errors.Join(ErrReauthRequired, err)
	}
	return ErrReauthRequired
}

func changeable(ctx context.Context, q *staffstore.Queries, actor, target uuid.UUID) error {
	if actor == target {
		return ErrSelfChange
	}
	ok, err := q.StaffIdentityExists(ctx, target)
	if err != nil {
		return fmt.Errorf("check staff identity: %w", err)
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}

func audit(ctx context.Context, q *staffstore.Queries, actor uuid.UUID, action, outcome string, target uuid.UUID) error {
	return auditOn(ctx, q, actor, action, outcome, "staff_identity", target)
}

// auditOn records a staff action on a target of targetType (none when target is uuid.Nil).
func auditOn(ctx context.Context, q *staffstore.Queries, actor uuid.UUID, action, outcome, targetType string, target uuid.UUID) error {
	p := staffstore.InsertStaffAuditEventParams{
		ActorID: uuid.NullUUID{UUID: actor, Valid: actor != uuid.Nil}, Action: action, Outcome: outcome, RequestID: requestID(ctx),
	}
	if target != uuid.Nil {
		p.TargetType = pgtype.Text{String: targetType, Valid: true}
		p.TargetID = uuid.NullUUID{UUID: target, Valid: true}
	}
	if err := q.InsertStaffAuditEvent(ctx, p); err != nil {
		return fmt.Errorf("insert staff audit event: %w", err)
	}
	return nil
}

func requestID(ctx context.Context) string {
	if id := httpx.RequestID(ctx); id != "" {
		return id
	}
	return "internal"
}
