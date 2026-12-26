package staffroles

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/store/staffstore"
)

// ErrAlreadyRequested means the caller already has an open request or grant for the organization.
var ErrAlreadyRequested = errors.New("you already have an open request or grant for this organization")

// Grant is one of a staff member's support access requests (ADR-0020).
type Grant struct {
	ID, OrgID   uuid.UUID
	OrgName     string // only while the grant is active
	Purpose     string
	Status      string // requested, active, expired, declined or revoked
	RequestedAt time.Time
	ExpiresAt   time.Time // zero until approved
}

// SupportView is an organization's setup as a support grant shows it.
type SupportView struct {
	OrgName     string
	ExpiresAt   time.Time
	Apps        []SupportApp
	Deployments []SupportDeployment
	Audit       []SupportAuditEvent
}

// SupportApp is an app and its channels.
type SupportApp struct {
	ID              uuid.UUID
	Name, Framework string
	Channels        []SupportChannel
}

// SupportChannel is a channel and its approval setting.
type SupportChannel struct {
	ID               uuid.UUID
	Name             string
	ApprovalRequired bool
}

// SupportDeployment is a deployment's state.
type SupportDeployment struct {
	ID, AppID, ChannelID uuid.UUID
	Platform, State      string
	UpdateNumber         int32
	RevisionNumber       int32 // a data deployment's revision (ADR-0028); 0 for code
	MaxBasisPoints       int32
	CreatedAt            time.Time
}

// SupportAuditEvent is an organization audit event without who did it.
type SupportAuditEvent struct {
	OccurredAt                 time.Time
	Action, Outcome, ActorType string
}

// RequestAccess asks an organization for read access (support role only).
// The organization's owners see purpose and the caller's name; nothing is
// readable until one of them approves.
func (s *Service) RequestAccess(ctx context.Context, actor, orgID uuid.UUID, purpose string) (Grant, error) {
	purpose = strings.TrimSpace(purpose)
	if n := len([]rune(purpose)); n < 10 || n > 500 {
		return Grant{}, fmt.Errorf("%w: the purpose must be 10 to 500 characters", ErrInvalidArgument)
	}
	if err := s.requireAny(ctx, actor, []Role{Support}, "support.request", orgID); err != nil {
		return Grant{}, err
	}
	var g Grant
	err := s.asStaff(ctx, actor, func(q *staffstore.Queries) error {
		name, err := q.SupportStaffName(ctx, actor)
		if err != nil {
			return fmt.Errorf("staff name: %w", err)
		}
		row, err := q.SupportRequestGrant(ctx, staffstore.SupportRequestGrantParams{OrgID: orgID, StaffID: actor, StaffName: truncateName(name), Purpose: purpose})
		if pe := new(pgconn.PgError); errors.As(err, &pe) {
			switch pe.Code {
			case "23505":
				return ErrAlreadyRequested
			case "23503": // no such organization; same answer as any unknown ID
				return ErrNotFound
			}
		}
		if err != nil {
			return fmt.Errorf("request grant: %w", err)
		}
		g = Grant{ID: row.ID, OrgID: orgID, Purpose: purpose, Status: "requested", RequestedAt: row.RequestedAt.Time}
		return auditOn(ctx, q, actor, "support.request", "success", "organization", orgID)
	})
	return g, err
}

// MyGrants lists one page of the caller's requests and grants, newest first,
// and the token for the next page ("" at the end).
func (s *Service) MyGrants(ctx context.Context, actor uuid.UUID, p paging.Request) ([]Grant, string, error) {
	bt, bid, err := paging.TimeArgs(p.Token)
	limit, search, err := checkPage(p, 200, err)
	if err != nil {
		return nil, "", err
	}
	if err := s.requireAny(ctx, actor, []Role{Support}, "support.list", uuid.Nil); err != nil {
		return nil, "", err
	}
	var out []Grant
	var next string
	err = s.asStaff(ctx, actor, func(q *staffstore.Queries) error {
		rows, err := q.SupportListMyGrants(ctx, staffstore.SupportListMyGrantsParams{StaffID: actor, BeforeTime: bt, BeforeID: bid, Search: search, MaxRows: limit + 1})
		if err != nil {
			return fmt.Errorf("list grants: %w", err)
		}
		rows, next = paging.Trim(rows, limit, func(r staffstore.SupportListMyGrantsRow) string { return paging.TimeToken(r.RequestedAt.Time, r.ID) })
		for _, r := range rows {
			out = append(out, Grant{ID: r.ID, OrgID: r.OrgID, OrgName: r.OrgName.String, Purpose: r.Purpose,
				Status: grantStatus(r.Status, r.ExpiresAt.Time), RequestedAt: r.RequestedAt.Time, ExpiresAt: r.ExpiresAt.Time})
		}
		return nil
	})
	return out, next, err
}

// View reads an organization's setup under the caller's active grant and
// records the view in the organization's audit log. Without a grant the
// database returns no rows and the answer is NotFound, like an unknown ID.
func (s *Service) View(ctx context.Context, actor, orgID uuid.UUID) (SupportView, error) {
	if err := s.requireAny(ctx, actor, []Role{Support}, "support.view", orgID); err != nil {
		return SupportView{}, err
	}
	var v SupportView
	err := s.asStaff(ctx, actor, func(q *staffstore.Queries) error {
		org, err := q.SupportViewOrganization(ctx, orgID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("support view: %w", err)
		}
		v.OrgName = org.Name
		grants, err := q.SupportListMyGrants(ctx, staffstore.SupportListMyGrantsParams{StaffID: actor, MaxRows: 50})
		if err != nil {
			return fmt.Errorf("list grants: %w", err)
		}
		for _, g := range grants {
			if g.OrgID == orgID && grantStatus(g.Status, g.ExpiresAt.Time) == "active" {
				v.ExpiresAt = g.ExpiresAt.Time
			}
		}
		if err := loadSupportView(ctx, q, orgID, &v); err != nil {
			return err
		}
		if err := q.SupportRecordView(ctx, staffstore.SupportRecordViewParams{OrgID: orgID, RequestID: requestID(ctx), TargetID: uuid.NullUUID{UUID: actor, Valid: true}}); err != nil {
			return fmt.Errorf("record view: %w", err)
		}
		return auditOn(ctx, q, actor, "support.view", "success", "organization", orgID)
	})
	if errors.Is(err, ErrNotFound) {
		if aerr := auditOn(ctx, staffstore.New(s.pool), actor, "support.view", "denied", "organization", orgID); aerr != nil {
			return SupportView{}, errors.Join(err, aerr)
		}
	}
	return v, err
}

func loadSupportView(ctx context.Context, q *staffstore.Queries, orgID uuid.UUID, v *SupportView) error {
	apps, err := q.SupportViewApps(ctx, orgID)
	if err != nil {
		return fmt.Errorf("support apps: %w", err)
	}
	channels, err := q.SupportViewChannels(ctx, orgID)
	if err != nil {
		return fmt.Errorf("support channels: %w", err)
	}
	byApp := map[uuid.UUID][]SupportChannel{}
	for _, c := range channels {
		byApp[c.AppID] = append(byApp[c.AppID], SupportChannel{ID: c.ID, Name: c.Name, ApprovalRequired: c.Protected})
	}
	for _, a := range apps {
		v.Apps = append(v.Apps, SupportApp{ID: a.ID, Name: a.Name, Framework: a.Framework, Channels: byApp[a.ID]})
	}
	deps, err := q.SupportViewDeployments(ctx, orgID)
	if err != nil {
		return fmt.Errorf("support deployments: %w", err)
	}
	for _, d := range deps {
		v.Deployments = append(v.Deployments, SupportDeployment{ID: d.ID, AppID: d.AppID, ChannelID: d.ChannelID, Platform: d.Platform,
			State: d.State, UpdateNumber: d.UpdateNumber, RevisionNumber: d.RevisionNumber, MaxBasisPoints: d.MaxBasisPoints, CreatedAt: d.CreatedAt.Time})
	}
	events, err := q.SupportViewAudit(ctx, orgID)
	if err != nil {
		return fmt.Errorf("support audit: %w", err)
	}
	for _, e := range events {
		v.Audit = append(v.Audit, SupportAuditEvent{OccurredAt: e.OccurredAt.Time, Action: e.Action, Outcome: e.Outcome, ActorType: e.ActorType})
	}
	return nil
}

// asStaff runs fn in a transaction where the database knows the staff
// identity, so support_grant_allows admits only this caller's grants.
func (s *Service) asStaff(ctx context.Context, actor uuid.UUID, fn func(*staffstore.Queries) error) error {
	return pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		q := staffstore.New(tx)
		if err := q.SupportSetStaff(ctx, staffstore.SupportSetStaffParams{StaffID: actor.String(), RequestID: requestID(ctx)}); err != nil {
			return fmt.Errorf("set staff: %w", err)
		}
		return fn(q)
	})
}

// grantStatus reports an active grant past its expiry as expired.
func grantStatus(status string, expiresAt time.Time) string {
	if status == "active" && !expiresAt.After(time.Now()) {
		return "expired"
	}
	return status
}

// truncateName keeps a display name within the column's 100 characters.
func truncateName(name string) string {
	r := []rune(strings.TrimSpace(name))
	if len(r) > 100 {
		r = r[:100]
	}
	if len(r) == 0 {
		return "PatchPilot support"
	}
	return string(r)
}
