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

	"github.com/sohantalukder/patchpilot/internal/platform/paging"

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

// ListMyOrganizations returns one page of the organizations the caller belongs
// to, by name, with their role, and the token for the next page ("" at the end).
func (s *Service) ListMyOrganizations(ctx context.Context, identityID uuid.UUID, p paging.Request) ([]MyOrganization, string, error) {
	ak, aid, err := paging.TextArgs(p.Token)
	limit, search, err := checkPage(p, 200, err)
	if err != nil {
		return nil, "", err
	}
	var out []MyOrganization
	var next string
	err = s.inTx(ctx, identityID, func(q *tenantstore.Queries) error {
		rows, err := q.ListMyOrganizations(ctx, tenantstore.ListMyOrganizationsParams{IdentityID: identityID, AfterKey: ak, AfterID: aid, Search: search, MaxRows: limit + 1})
		if err != nil {
			return fmt.Errorf("list organizations: %w", err)
		}
		rows, next = paging.Trim(rows, limit, func(r tenantstore.ListMyOrganizationsRow) string { return paging.TextToken(r.SortKey, r.ID) })
		for _, r := range rows {
			out = append(out, MyOrganization{Organization: Organization{r.ID, r.Name, r.CreatedAt.Time}, Role: authz.Role(r.Role), DeleteAfter: r.DeleteAfter.Time})
		}
		return nil
	})
	return out, next, err
}

// GetOrganization returns an organization the caller belongs to, with their role.
func (s *Service) GetOrganization(ctx context.Context, identityID, orgID uuid.UUID) (MyOrganization, error) {
	var out MyOrganization
	err := s.withMember(ctx, identityID, orgID, authz.OrgRead, "organization.read", func(q *tenantstore.Queries, m member) error {
		row, err := q.GetOrganization(ctx, orgID)
		if err != nil {
			return notFound(err, "get organization")
		}
		out = MyOrganization{Organization: Organization{row.ID, row.Name, row.CreatedAt.Time}, Role: m.role}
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
func (s *Service) ListAuditEvents(ctx context.Context, identityID, orgID uuid.UUID, p paging.Request) (AuditPage, error) {
	limit := paging.Size(p.Size, 100, 200)
	params := tenantstore.ListAuditEventsParams{OrgID: orgID, MaxRows: limit + 1}
	t, id, ok, err := paging.ParseTimeToken(p.Token)
	if ok {
		params.BeforeTime = pgtype.Timestamptz{Time: t, Valid: true}
		params.BeforeID = uuid.NullUUID{UUID: id, Valid: true}
	}
	if err == nil {
		params.Search, err = paging.Pattern(p.Search)
	}
	if err != nil {
		return AuditPage{}, fmt.Errorf("%w: %v", ErrInvalidArgument, err)
	}
	var page AuditPage
	err = s.withMember(ctx, identityID, orgID, authz.AuditRead, "audit.read", func(qs *tenantstore.Queries, _ member) error {
		rows, err := qs.ListAuditEvents(ctx, params)
		if err != nil {
			return fmt.Errorf("list audit events: %w", err)
		}
		if len(rows) > int(limit) {
			rows = rows[:limit]
			last := rows[len(rows)-1]
			page.NextPageToken = paging.TimeToken(last.OccurredAt.Time, last.ID)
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
