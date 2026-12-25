package webhooks

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

// SecretPrefix marks endpoint signing secrets so secret scanners can find leaked ones.
const SecretPrefix = "ppwh_"

// SecretHintLen is how much of a secret is kept in clear to recognise it in lists.
const SecretHintLen = len(SecretPrefix) + 6

// NewSecret returns a fresh signing secret: the prefix and 32 random bytes, base64url.
func NewSecret() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // never fails since Go 1.24
	return SecretPrefix + base64.RawURLEncoding.EncodeToString(b)
}

// Sealer encrypts endpoint secrets at rest (AES-256-GCM, random nonce). The
// HMAC needs the secret itself, so it can't be hashed like an API token.
type Sealer struct{ aead cipher.AEAD }

// NewSealer derives the AES key from WEBHOOK_SECRET_KEY with HKDF-SHA256.
func NewSealer(key string) (*Sealer, error) {
	if len(key) < 32 {
		return nil, errors.New("the webhook secret key must be at least 32 characters")
	}
	k, err := hkdf.Key(sha256.New, []byte(key), nil, "patchpilot webhook secrets v1", 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return &Sealer{aead: aead}, nil
}

// Seal encrypts secret for one endpoint; the endpoint ID is bound as
// additional data, so a sealed secret copied to another endpoint won't open.
func (s *Sealer) Seal(secret string, endpointID uuid.UUID) []byte {
	return s.aead.Seal(nil, nil, []byte(secret), endpointID[:])
}

// Open decrypts a secret sealed for endpointID.
func (s *Sealer) Open(sealed []byte, endpointID uuid.UUID) (string, error) {
	b, err := s.aead.Open(nil, nil, sealed, endpointID[:])
	if err != nil {
		return "", fmt.Errorf("open webhook secret: %w", err)
	}
	return string(b), nil
}
