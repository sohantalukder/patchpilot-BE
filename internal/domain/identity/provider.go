package identity

import (
	"context"
	"time"
)

// Claims are the verified ID token facts the service keeps.
type Claims struct {
	Issuer  string
	Subject string
	Email   string // empty unless the IdP marks it verified
	Name    string
	// AuthTime is the ID token's auth_time; zero when absent.
	AuthTime time.Time
}

// Provider is the IdP boundary: building the authorization URL and turning a
// code into verified claims. OIDCProvider is the real one; tests use doubles.
type Provider interface {
	// AuthCodeURL builds the authorization request. reauth asks the IdP to
	// authenticate again even with a live IdP session (max_age=0, prompt=login).
	AuthCodeURL(ctx context.Context, state, nonce, codeVerifier string, reauth bool) (string, error)
	Exchange(ctx context.Context, code, codeVerifier, nonce string) (Claims, error)
}
