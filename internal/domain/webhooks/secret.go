package webhooks

import (
	"crypto/rand"
	"encoding/base64"

	"github.com/sohantalukder/patchpilot/internal/platform/sealing"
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

// sealLabel is the HKDF label of endpoint secrets. It must never change:
// secrets sealed under it are in the database.
const sealLabel = "patchpilot webhook secrets v1"

// NewSealer derives the endpoint secret sealer from WEBHOOK_SECRET_KEY. The
// HMAC needs the secret itself, so it can't be hashed like an API token.
func NewSealer(key string, previous ...string) (*sealing.Sealer, error) {
	return sealing.New(key, sealLabel, previous...)
}
