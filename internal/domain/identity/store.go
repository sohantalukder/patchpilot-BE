package identity

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

// ErrNotFound is what a Store returns for a missing, used, expired or revoked row.
var ErrNotFound = errors.New("not found")

// LoginFlow is a pending sign-in, stored under the hash of its state.
type LoginFlow struct {
	StateHash    []byte
	CodeVerifier string
	Nonce        string
	ReturnTo     string
	// StepUp: the flow is a step-up (re-authentication or two-factor setup),
	// which always asks for the email code. Only the customer store keeps it.
	StepUp bool
}

// ActiveSession is a live session and its identity.
type ActiveSession struct {
	ID         uuid.UUID
	Identity   Identity
	NeedsTouch bool // last seen long enough ago that the idle expiry should slide
}

// Store keeps one surface's identities, login flows and sessions. Customer and
// staff use separate implementations over separate schemas (ADR-0003), so a
// binary links only its own. Every expiry uses the database clock.
type Store interface {
	DeleteExpiredLoginFlows(ctx context.Context) error
	InsertLoginFlow(ctx context.Context, f LoginFlow, ttl time.Duration) error
	// TakeLoginFlow deletes and returns an unexpired flow; ErrNotFound otherwise.
	TakeLoginFlow(ctx context.Context, stateHash []byte) (LoginFlow, error)
	UpsertIdentity(ctx context.Context, c Claims) (uuid.UUID, error)
	InsertSession(ctx context.Context, identityID uuid.UUID, tokenHash []byte, authTime time.Time, idle, absolute time.Duration) error
	// ActiveSession returns an unrevoked, unexpired session; ErrNotFound otherwise.
	ActiveSession(ctx context.Context, tokenHash []byte) (ActiveSession, error)
	// TouchSession slides the idle expiry, never past the absolute expiry.
	TouchSession(ctx context.Context, id uuid.UUID, idle time.Duration) error
	RevokeSession(ctx context.Context, tokenHash []byte) error
	// RevokeIdentitySessions ends every live session of identityID.
	RevokeIdentitySessions(ctx context.Context, identityID uuid.UUID) error
	// RevokeSubjectSessions ends every live session of the identity known as
	// (issuer, subject) and returns its ID; ErrNotFound if there is none.
	RevokeSubjectSessions(ctx context.Context, issuer, subject string) (uuid.UUID, error)
	// RecordEvent appends a sign-in or sign-out event; identityID may be uuid.Nil.
	RecordEvent(ctx context.Context, identityID uuid.UUID, action, outcome, requestID string) error
}
