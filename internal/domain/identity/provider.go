package identity

import "context"

// Claims are the verified ID token facts the service keeps.
type Claims struct {
	Issuer  string
	Subject string
	Email   string // empty unless the IdP marks it verified
	Name    string
}

// Provider is the IdP boundary: building the authorization URL and turning a
// code into verified claims. OIDCProvider is the real one; tests use doubles.
type Provider interface {
	AuthCodeURL(ctx context.Context, state, nonce, codeVerifier string) (string, error)
	Exchange(ctx context.Context, code, codeVerifier, nonce string) (Claims, error)
}
