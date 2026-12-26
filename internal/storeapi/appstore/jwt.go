package appstore

import (
	"fmt"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

// tokenLifetime stays under Apple's 20-minute limit for API tokens.
const tokenLifetime = 15 * time.Minute

// token signs a fresh ES256 API token. A new token per call costs one
// P-256 signature and means none is ever cached or reused.
func (c *Client) token() (string, error) {
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: c.key},
		(&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", c.keyID))
	if err != nil {
		return "", fmt.Errorf("app store connect: signer: %w", err)
	}
	now := c.now()
	tok, err := jwt.Signed(signer).Claims(jwt.Claims{
		Issuer:   c.issuerID,
		IssuedAt: jwt.NewNumericDate(now),
		Expiry:   jwt.NewNumericDate(now.Add(tokenLifetime)),
		Audience: jwt.Audience{"appstoreconnect-v1"},
	}).Serialize()
	if err != nil {
		return "", fmt.Errorf("app store connect: sign token: %w", err)
	}
	return tok, nil
}
