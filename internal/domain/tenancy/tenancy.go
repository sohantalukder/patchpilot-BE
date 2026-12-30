// Package tenancy manages customer organizations, memberships and
// invitations (P2.3). Every operation on an organization goes through
// Service.withMember, which verifies membership and the required permission
// (internal/domain/authz) before setting the transaction's tenant context
// (ADR-0004). Writes and denied attempts are audited.
package tenancy

import (
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/authz"
)

// Errors returned to transports. Their text is safe to show.
var (
	// ErrNotFound covers both "does not exist" and "you are not a member", so
	// IDs of other tenants' resources reveal nothing.
	ErrNotFound           = errors.New("not found")
	ErrPermissionDenied   = errors.New("your role does not allow this")
	ErrInvalidArgument    = errors.New("invalid argument")
	ErrFinalOwner         = errors.New("an organization must keep at least one owner")
	ErrAlreadyMember      = errors.New("already a member of this organization")
	ErrInvitationUnusable = errors.New("this invitation is invalid, expired, revoked or already used")
	ErrEmailMismatch      = errors.New("this invitation was sent to a different email address")
	ErrAlreadyExists      = errors.New("already exists")
	ErrQuotaExceeded      = errors.New("quota exceeded")
	ErrConflict           = errors.New("conflict")
)

// Organization is a tenant.
type Organization struct {
	ID        uuid.UUID
	Name      string
	CreatedAt time.Time
}

// MyOrganization is an organization with the caller's role in it.
type MyOrganization struct {
	Organization
	Role authz.Role
	// DeleteAfter is when a scheduled purge runs (ADR-0038); zero when none is scheduled.
	DeleteAfter time.Time
}

// Member is one membership with the member's profile.
type Member struct {
	ID          uuid.UUID
	IdentityID  uuid.UUID
	Role        authz.Role
	Email       string
	DisplayName string
	JoinedAt    time.Time
}

// Invitation is a pending invitation. The token is only returned once, at creation.
type Invitation struct {
	ID        uuid.UUID
	Email     string
	Role      authz.Role
	CreatedAt time.Time
	ExpiresAt time.Time
}

// NewInvitation is a created invitation and its one-time token.
type NewInvitation struct {
	Invitation
	Token string
}

// AuditEvent is one entry of an organization's audit log. It holds IDs only.
type AuditEvent struct {
	ID         uuid.UUID
	OccurredAt time.Time
	Action     string
	Outcome    string
	ActorType  string
	ActorID    uuid.UUID
	ActorName  string // the member's name, the API token's name, or "PatchPilot"
	TargetType string
	TargetID   uuid.UUID
	RequestID  string
}

// InvitationTTL is how long an invitation link works.
const InvitationTTL = 7 * 24 * time.Hour
