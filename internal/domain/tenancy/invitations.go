package tenancy

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// CreateInvitation invites email to the organization with role. The token is
// returned once; only its SHA-256 is stored.
func (s *Service) CreateInvitation(ctx context.Context, identityID, orgID uuid.UUID, email, role string) (NewInvitation, error) {
	email, err := inviteEmail(email)
	if err != nil {
		return NewInvitation{}, err
	}
	r, err := authz.ParseRole(role)
	if err != nil || r == authz.Owner {
		return NewInvitation{}, fmt.Errorf("%w: invitation role must be a known role other than owner", ErrInvalidArgument)
	}
	token := newToken()
	var out NewInvitation
	err = s.withMember(ctx, identityID, orgID, authz.InvitationsManage, "invitation.create", func(q *tenantstore.Queries, m member) error {
		if !m.role.CanAssign(r) {
			return ErrPermissionDenied
		}
		if err := allowSeat(ctx, q, orgID, r, true); err != nil {
			return err
		}
		row, err := q.InsertInvitation(ctx, tenantstore.InsertInvitationParams{
			OrgID: orgID, Email: email, Role: string(r), TokenHash: hashToken(token),
			InvitedBy: identityID, TtlSeconds: InvitationTTL.Seconds(),
		})
		if err != nil {
			return fmt.Errorf("insert invitation: %w", err)
		}
		out = NewInvitation{Invitation{ID: row.ID, Email: email, Role: r, ExpiresAt: row.ExpiresAt.Time}, token}
		return audit(ctx, q, m, "invitation.create", "success", "invitation", row.ID)
	})
	return out, err
}

// ListInvitations returns one page of pending, unexpired invitations, oldest
// first, and the token for the next page ("" at the end).
func (s *Service) ListInvitations(ctx context.Context, identityID, orgID uuid.UUID, p paging.Request) ([]Invitation, string, error) {
	at, aid, err := paging.TimeArgs(p.Token)
	limit, search, err := checkPage(p, 200, err)
	if err != nil {
		return nil, "", err
	}
	var out []Invitation
	var next string
	err = s.withMember(ctx, identityID, orgID, authz.InvitationsManage, "invitation.list", func(q *tenantstore.Queries, _ member) error {
		rows, err := q.ListPendingInvitations(ctx, tenantstore.ListPendingInvitationsParams{OrgID: orgID, AfterTime: at, AfterID: aid, Search: search, MaxRows: limit + 1})
		if err != nil {
			return fmt.Errorf("list invitations: %w", err)
		}
		rows, next = paging.Trim(rows, limit, func(r tenantstore.ListPendingInvitationsRow) string { return paging.TimeToken(r.CreatedAt.Time, r.ID) })
		for _, r := range rows {
			out = append(out, Invitation{ID: r.ID, Email: r.Email, Role: authz.Role(r.Role), CreatedAt: r.CreatedAt.Time, ExpiresAt: r.ExpiresAt.Time})
		}
		return nil
	})
	return out, next, err
}

// RevokeInvitation stops a pending invitation from being accepted.
func (s *Service) RevokeInvitation(ctx context.Context, identityID, orgID, invitationID uuid.UUID) error {
	return s.withMember(ctx, identityID, orgID, authz.InvitationsManage, "invitation.revoke", func(q *tenantstore.Queries, m member) error {
		n, err := q.RevokeInvitation(ctx, tenantstore.RevokeInvitationParams{OrgID: orgID, InvitationID: invitationID})
		if err != nil {
			return fmt.Errorf("revoke invitation: %w", err)
		}
		if n == 0 {
			return ErrNotFound
		}
		return audit(ctx, q, m, "invitation.revoke", "success", "invitation", invitationID)
	})
}

// AcceptInvitation joins the caller to the invitation's organization. The
// caller's verified email must match the invited address, and the token works once.
func (s *Service) AcceptInvitation(ctx context.Context, identityID uuid.UUID, token string) (MyOrganization, error) {
	if len(token) < 40 || len(token) > 64 {
		return MyOrganization{}, ErrInvitationUnusable
	}
	var out MyOrganization
	err := s.inTx(ctx, identityID, func(q *tenantstore.Queries) error {
		if err := set(ctx, q, "app.invite_hash", hex.EncodeToString(hashToken(token))); err != nil {
			return err
		}
		inv, err := q.GetInvitationByToken(ctx, hashToken(token))
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !inv.Usable) {
			return ErrInvitationUnusable
		}
		if err != nil {
			return fmt.Errorf("get invitation: %w", err)
		}
		email, err := q.GetIdentityEmail(ctx, identityID)
		if err != nil {
			return fmt.Errorf("get identity email: %w", err)
		}
		if email == "" || !strings.EqualFold(email, inv.Email) {
			return ErrEmailMismatch
		}
		if _, err := q.GetMembership(ctx, tenantstore.GetMembershipParams{OrgID: inv.OrgID, IdentityID: identityID}); err == nil {
			return ErrAlreadyMember
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("get membership: %w", err)
		}
		if err := set(ctx, q, "app.org_id", inv.OrgID.String()); err != nil {
			return err
		}
		if active, err := q.OrganizationActive(ctx, inv.OrgID); err != nil || !active {
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("organization active: %w", err)
			}
			return ErrInvitationUnusable
		}
		if err := allowSeat(ctx, q, inv.OrgID, authz.Role(inv.Role), false); err != nil {
			return err
		}
		n, err := q.MarkInvitationAccepted(ctx, tenantstore.MarkInvitationAcceptedParams{OrgID: inv.OrgID, InvitationID: inv.ID, IdentityID: uuid.NullUUID{UUID: identityID, Valid: true}})
		if err != nil {
			return fmt.Errorf("accept invitation: %w", err)
		}
		if n == 0 {
			return ErrInvitationUnusable
		}
		mid, err := q.InsertMembership(ctx, tenantstore.InsertMembershipParams{OrgID: inv.OrgID, IdentityID: identityID, Role: inv.Role})
		if err != nil {
			return fmt.Errorf("insert membership: %w", err)
		}
		org, err := q.GetOrganization(ctx, inv.OrgID)
		if err != nil {
			return fmt.Errorf("get organization: %w", err)
		}
		out = MyOrganization{Organization: Organization{org.ID, org.Name, org.CreatedAt.Time}, Role: authz.Role(inv.Role)}
		m := member{identityID: identityID, orgID: inv.OrgID, role: authz.Role(inv.Role)}
		if err := audit(ctx, q, m, "invitation.accept", "success", "invitation", inv.ID); err != nil {
			return err
		}
		return audit(ctx, q, m, "member.add", "success", "membership", mid)
	})
	return out, err
}

func inviteEmail(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || len(s) > 320 {
		return "", fmt.Errorf("%w: a single plain email address is required", ErrInvalidArgument)
	}
	return s, nil
}

// newToken is 256 random bits, base64url without padding (43 characters).
func newToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand failed: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func hashToken(t string) []byte {
	sum := sha256.Sum256([]byte(t))
	return sum[:]
}
