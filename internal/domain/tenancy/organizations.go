package tenancy

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// CreateOrganization creates an organization with the caller as its only owner.
func (s *Service) CreateOrganization(ctx context.Context, identityID uuid.UUID, name string) (Organization, error) {
	name, err := orgName(name)
	if err != nil {
		return Organization{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Organization{}, err
	}
	var org Organization
	err = s.inTx(ctx, identityID, func(q *tenantstore.Queries) error {
		if err := set(ctx, q, "app.org_id", id.String()); err != nil {
			return err
		}
		row, err := q.InsertOrganization(ctx, tenantstore.InsertOrganizationParams{ID: id, Name: name})
		if err != nil {
			return fmt.Errorf("insert organization: %w", err)
		}
		org = Organization{ID: row.ID, Name: row.Name, CreatedAt: row.CreatedAt.Time}
		mid, err := q.InsertMembership(ctx, tenantstore.InsertMembershipParams{OrgID: id, IdentityID: identityID, Role: string(authz.Owner)})
		if err != nil {
			return fmt.Errorf("insert owner membership: %w", err)
		}
		m := member{identityID: identityID, orgID: id, role: authz.Owner}
		if err := audit(ctx, q, m, "organization.create", "success", "organization", id); err != nil {
			return err
		}
		return audit(ctx, q, m, "member.add", "success", "membership", mid)
	})
	return org, err
}

// ListMyOrganizations returns the organizations the caller belongs to, with their role.
func (s *Service) ListMyOrganizations(ctx context.Context, identityID uuid.UUID) ([]MyOrganization, error) {
	var out []MyOrganization
	err := s.inTx(ctx, identityID, func(q *tenantstore.Queries) error {
		rows, err := q.ListMyOrganizations(ctx, identityID)
		if err != nil {
			return fmt.Errorf("list organizations: %w", err)
		}
		for _, r := range rows {
			out = append(out, MyOrganization{Organization{r.ID, r.Name, r.CreatedAt.Time}, authz.Role(r.Role)})
		}
		return nil
	})
	return out, err
}

// GetOrganization returns an organization the caller belongs to, with their role.
func (s *Service) GetOrganization(ctx context.Context, identityID, orgID uuid.UUID) (MyOrganization, error) {
	var out MyOrganization
	err := s.withMember(ctx, identityID, orgID, authz.OrgRead, "organization.read", func(q *tenantstore.Queries, m member) error {
		row, err := q.GetOrganization(ctx, orgID)
		if err != nil {
			return notFound(err, "get organization")
		}
		out = MyOrganization{Organization{row.ID, row.Name, row.CreatedAt.Time}, m.role}
		return nil
	})
	return out, err
}

// RenameOrganization changes an organization's display name.
func (s *Service) RenameOrganization(ctx context.Context, identityID, orgID uuid.UUID, name string) (Organization, error) {
	name, err := orgName(name)
	if err != nil {
		return Organization{}, err
	}
	var out Organization
	err = s.withMember(ctx, identityID, orgID, authz.OrgUpdate, "organization.update", func(q *tenantstore.Queries, m member) error {
		row, err := q.UpdateOrganizationName(ctx, tenantstore.UpdateOrganizationNameParams{OrgID: orgID, Name: name})
		if err != nil {
			return notFound(err, "rename organization")
		}
		out = Organization{row.ID, row.Name, row.CreatedAt.Time}
		return audit(ctx, q, m, "organization.update", "success", "organization", orgID)
	})
	return out, err
}

// ListAuditEvents returns the organization's most recent audit events.
func (s *Service) ListAuditEvents(ctx context.Context, identityID, orgID uuid.UUID, q AuditQuery) (AuditPage, error) {
	limit := q.PageSize
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	params := tenantstore.ListAuditEventsParams{OrgID: orgID, MaxRows: limit + 1}
	if q.PageToken != "" {
		t, id, err := parseAuditCursor(q.PageToken)
		if err != nil {
			return AuditPage{}, err
		}
		params.BeforeTime = pgtype.Timestamptz{Time: t, Valid: true}
		params.BeforeID = uuid.NullUUID{UUID: id, Valid: true}
	}
	search := strings.TrimSpace(q.Search)
	if utf8.RuneCountInString(search) > 100 {
		return AuditPage{}, fmt.Errorf("%w: search is at most 100 characters", ErrInvalidArgument)
	}
	if search != "" {
		params.Search = "%" + likeEscaper.Replace(search) + "%"
	}
	var page AuditPage
	err := s.withMember(ctx, identityID, orgID, authz.AuditRead, "audit.read", func(qs *tenantstore.Queries, _ member) error {
		rows, err := qs.ListAuditEvents(ctx, params)
		if err != nil {
			return fmt.Errorf("list audit events: %w", err)
		}
		if len(rows) > int(limit) {
			rows = rows[:limit]
			last := rows[len(rows)-1]
			page.NextPageToken = auditCursor(last.OccurredAt.Time, last.ID)
		}
		for _, r := range rows {
			page.Events = append(page.Events, AuditEvent{
				ID: r.ID, OccurredAt: r.OccurredAt.Time, Action: r.Action, Outcome: r.Outcome,
				ActorType: r.ActorType, ActorID: r.ActorID.UUID, ActorName: r.ActorName, TargetType: r.TargetType.String,
				TargetID: r.TargetID.UUID, RequestID: r.RequestID,
			})
		}
		return nil
	})
	return page, err
}

// orgName trims and validates a display name: 1–100 characters, no control characters.
func orgName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); n < 1 || n > 100 || !utf8.ValidString(s) || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return "", fmt.Errorf("%w: organization name must be 1 to 100 characters without control characters", ErrInvalidArgument)
	}
	return s, nil
}

func notFound(err error, what string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return fmt.Errorf("%s: %w", what, err)
}
