// Package identity signs customers and staff in through OIDC and keeps their
// server-side sessions (ADR-0003, docs/security/p2-1-customer-signin.md,
// docs/security/p2-2-staff-signin.md). Each surface gets its own Service with
// its own Store, provider and timeouts.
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
	// AuthTime is when the person last authenticated at the IdP (ID token
	// auth_time); zero if the IdP did not say. Step-up checks use it.
	AuthTime time.Time
	// TwoFactor says the person's latest sign-in proved a second factor.
	// Customers only; staff always sign in with MFA (required acr).
	TwoFactor bool
	// Username is the IdP's preferred_username (customers only).
	Username string
	// EmailCodeOff: the person turned off the emailed code for ordinary
	// sign-ins (customers only, email_code.go).
	EmailCodeOff bool
}

// Errors returned to transports. Their text is safe to show; causes are logged.
var (
	ErrUnauthenticated      = errors.New("sign-in required")
	ErrInvalidLogin         = errors.New("sign-in could not be completed; start again")
	ErrProviderUnavailable  = errors.New("sign-in is temporarily unavailable")
	ErrInvalidLogout        = errors.New("logout token rejected")
	ErrProviderSessionEnded = errors.New("your sign-in provider has signed you out; sign in again to change your profile")
	ErrActionUnavailable    = errors.New("this account change isn't available here; use your sign-in provider's account page")
)

// Timeouts for login flows and sessions.
type Timeouts struct {
	LoginFlow       time.Duration
	SessionIdle     time.Duration
	SessionAbsolute time.Duration
}

// CustomerTimeouts follow ADR-0003 for customer sessions.
var CustomerTimeouts = Timeouts{
	LoginFlow:       10 * time.Minute,
	SessionIdle:     30 * time.Minute,
	SessionAbsolute: 12 * time.Hour,
}

// StaffTimeouts are shorter (ADR-0003) and match the staff realm's own SSO
// limits, so the API session never outlives the IdP session it came from.
var StaffTimeouts = Timeouts{
	LoginFlow:       5 * time.Minute,
	SessionIdle:     15 * time.Minute,
	SessionAbsolute: 8 * time.Hour,
}
