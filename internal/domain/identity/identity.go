// Package identity signs customers in through OIDC and keeps their server-side
// sessions (ADR-0003, docs/security/p2-1-customer-signin.md).
package identity

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

// Identity is a signed-in person, keyed by (issuer, subject) at the IdP.
type Identity struct {
	ID          uuid.UUID
	Email       string
	DisplayName string
}

// Errors returned to transports. Their text is safe to show; causes are logged.
var (
	ErrUnauthenticated     = errors.New("sign-in required")
	ErrInvalidLogin        = errors.New("sign-in could not be completed; start again")
	ErrProviderUnavailable = errors.New("sign-in is temporarily unavailable")
)

// Timeouts for login flows and sessions.
type Timeouts struct {
	LoginFlow       time.Duration
	SessionIdle     time.Duration
	SessionAbsolute time.Duration
}

// DefaultTimeouts follow ADR-0003 for customer sessions.
var DefaultTimeouts = Timeouts{
	LoginFlow:       10 * time.Minute,
	SessionIdle:     30 * time.Minute,
	SessionAbsolute: 12 * time.Hour,
}
