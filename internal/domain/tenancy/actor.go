package tenancy

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// Actor is who calls an app or release operation: a signed-in member (the
// dashboard) or an API token (the CLI and CI).
type Actor struct {
	identityID uuid.UUID
	token      *TokenPrincipal
}

// IdentityActor is a signed-in member.
func IdentityActor(identityID uuid.UUID) Actor { return Actor{identityID: identityID} }

// TokenActor is an authenticated API token.
func TokenActor(p TokenPrincipal) Actor { return Actor{token: &p} }

// need is what an operation requires: a member permission, an API token scope,
// or both. An empty field means that kind of caller may not do it at all.
type need struct {
	perm  authz.Permission
	scope string
}

// as runs fn behind the right gate: withMember for identities, withToken for tokens.
func (s *Service) as(ctx context.Context, a Actor, orgID uuid.UUID, n need, action string, fn func(q *tenantstore.Queries, m member) error) error {
	if a.token != nil {
		return s.withToken(ctx, *a.token, orgID, n.scope, action, fn)
	}
	return s.withMember(ctx, a.identityID, orgID, n.perm, action, fn)
}

// withToken is the API token gate: the token acts only for its own
// organization (others are NotFound) and only within its scopes (missing
// scope: ErrPermissionDenied, audited). It then sets the tenant context and runs fn.
func (s *Service) withToken(ctx context.Context, p TokenPrincipal, orgID uuid.UUID, scope, action string, fn func(q *tenantstore.Queries, m member) error) error {
	if orgID != p.OrgID {
		return ErrNotFound
	}
	m := member{identityID: p.TokenID, orgID: orgID, actorType: "api_token"}
	err := inPool(ctx, s.pool, func(q *tenantstore.Queries) error {
		if err := set(ctx, q, "app.org_id", orgID.String()); err != nil {
			return err
		}
		active, err := q.OrganizationActive(ctx, orgID)
		if err != nil {
			return notFound(err, "organization active")
		}
		if !active {
			return ErrNotFound
		}
		if scope == "" || !slices.Contains(p.Scopes, scope) {
			return ErrPermissionDenied
		}
		return fn(q, m)
	})
	if errors.Is(err, ErrPermissionDenied) {
		aerr := inPool(ctx, s.pool, func(q *tenantstore.Queries) error {
			if err := set(ctx, q, "app.org_id", orgID.String()); err != nil {
				return err
			}
			return audit(ctx, q, m, action, "denied", "", uuid.Nil)
		})
		return errors.Join(err, aerr)
	}
	return err
}

// actorType is how audit events and created_by_type name m.
func (m member) actorTypeOrIdentity() string {
	if m.actorType == "" {
		return "identity"
	}
	return m.actorType
}

// isUniqueViolation reports a Postgres unique constraint failure (SQLSTATE 23505).
func isUniqueViolation(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}
