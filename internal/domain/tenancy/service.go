package tenancy

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/domain/billing"
	"github.com/sohantalukder/patchpilot/internal/domain/webhooks"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/notify"
	"github.com/sohantalukder/patchpilot/internal/platform/objstore"
	"github.com/sohantalukder/patchpilot/internal/platform/sealing"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// Service runs tenancy operations as the customer API role.
type Service struct {
	pool    *pgxpool.Pool
	staging *objstore.Store
	// monitor reads stored screenshots (read-only credential); nil means off.
	monitor *objstore.Store
	jobs    *river.Client[pgx.Tx]
	pay     *billing.Paddle
	mail    notify.Mailer
	// Alert webhooks (ADR-0026); nil hookSecrets means off.
	hookSecrets *sealing.Sealer
	hookGuard   webhooks.Guard
	// Stored store keys (ADR-0031); nil means off, CLI-only.
	storeKeys *sealing.Sealer
}

// NewService uses pool, which must connect as pp_customer_api; staging,
// which holds customer-api's storage credential (write to staging only);
// jobs, an insert-only River client for the worker's jobs; and pay, the
// Paddle adapter (nil: billing is off and paid actions are unavailable).
func NewService(pool *pgxpool.Pool, staging *objstore.Store, jobs *river.Client[pgx.Tx], pay *billing.Paddle) *Service {
	return &Service{pool: pool, staging: staging, jobs: jobs, pay: pay}
}

// member is the verified caller inside withMember.
type member struct {
	identityID uuid.UUID // the person, or the API token for actorType "api_token"
	orgID      uuid.UUID
	role       authz.Role
	actorType  string // "" means "identity"
}

// inTx runs fn in a transaction whose RLS identity context is identityID.
func (s *Service) inTx(ctx context.Context, identityID uuid.UUID, fn func(q *tenantstore.Queries) error) error {
	if identityID == uuid.Nil {
		return ErrNotFound
	}
	return pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		q := tenantstore.New(tx)
		if err := set(ctx, q, "app.identity_id", identityID.String()); err != nil {
			return err
		}
		return fn(q)
	})
}

// withMember is the single authorization gate for organization operations: it
// loads the caller's membership in orgID (none: ErrNotFound), checks perm
// (missing: ErrPermissionDenied, audited), then sets the tenant context and
// runs fn. fn may also return ErrPermissionDenied after finer checks; that
// is audited the same way and nothing fn wrote is kept.
func (s *Service) withMember(ctx context.Context, identityID, orgID uuid.UUID, perm authz.Permission, action string, fn func(q *tenantstore.Queries, m member) error) error {
	var m member
	err := s.inTx(ctx, identityID, func(q *tenantstore.Queries) error {
		row, err := q.GetMembership(ctx, tenantstore.GetMembershipParams{OrgID: orgID, IdentityID: identityID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get membership: %w", err)
		}
		// An organization waiting for its purge answers as if it were gone (ADR-0038).
		if row.DeleteAfter.Valid {
			return ErrNotFound
		}
		m = member{identityID: identityID, orgID: orgID, role: authz.Role(row.Role)}
		if err := set(ctx, q, "app.org_id", orgID.String()); err != nil {
			return err
		}
		if !m.role.Can(perm) {
			return ErrPermissionDenied
		}
		return fn(q, m)
	})
	if errors.Is(err, ErrPermissionDenied) {
		if aerr := s.auditDenied(ctx, m, action); aerr != nil {
			return errors.Join(err, aerr)
		}
	}
	return err
}

// auditDenied records a refused action in its own transaction, because the
// refused transaction was rolled back.
func (s *Service) auditDenied(ctx context.Context, m member, action string) error {
	return s.inTx(ctx, m.identityID, func(q *tenantstore.Queries) error {
		if err := set(ctx, q, "app.org_id", m.orgID.String()); err != nil {
			return err
		}
		return audit(ctx, q, m, action, "denied", "", uuid.Nil)
	})
}

// audit appends an event for m's organization. Only IDs are stored.
func audit(ctx context.Context, q *tenantstore.Queries, m member, action, outcome, targetType string, targetID uuid.UUID) error {
	p := tenantstore.InsertAuditEventParams{
		OrgID: m.orgID, Action: action, Outcome: outcome, RequestID: requestID(ctx),
		ActorType: "identity", ActorID: uuid.NullUUID{UUID: m.identityID, Valid: true},
	}
	if m.actorType != "" {
		p.ActorType = m.actorType
	}
	if targetType != "" {
		p.TargetType.String, p.TargetType.Valid = targetType, true
		p.TargetID = uuid.NullUUID{UUID: targetID, Valid: true}
	}
	if err := q.InsertAuditEvent(ctx, p); err != nil {
		return fmt.Errorf("insert audit event: %w", err)
	}
	return nil
}

func set(ctx context.Context, q *tenantstore.Queries, name, value string) error {
	if err := q.SetTenantSetting(ctx, tenantstore.SetTenantSettingParams{Name: name, Value: value}); err != nil {
		return fmt.Errorf("set %s: %w", name, err)
	}
	return nil
}

// requestID ties audit events to request logs; calls outside HTTP get "internal".
func requestID(ctx context.Context) string {
	if id := httpx.RequestID(ctx); id != "" {
		return id
	}
	return "internal"
}
