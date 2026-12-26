// Package sealing encrypts secrets at rest that the server must read back:
// alert webhook signing secrets (ADR-0026) and stored store credentials
// (ADR-0031). AES-256-GCM with a random nonce, under a key derived from a
// configured secret with HKDF-SHA256 and a label per use, so one use's
// sealed values never open under another's. Each value is bound to its row ID.
package sealing

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

// MinKeyLen is the shortest configured key accepted.
const MinKeyLen = 32

// Sealer seals and opens values for one use.
type Sealer struct{ aead cipher.AEAD }

// New derives the AES key for label from key (at least MinKeyLen characters).
func New(key, label string) (*Sealer, error) {
	if len(key) < MinKeyLen {
		return nil, fmt.Errorf("the sealing key must be at least %d characters", MinKeyLen)
	}
	if label == "" {
		return nil, errors.New("a sealing label is required")
	}
	k, err := hkdf.Key(sha256.New, []byte(key), nil, label, 32)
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

// Seal encrypts plain for one row; the row ID is bound as additional data,
// so a sealed value copied to another row won't open.
func (s *Sealer) Seal(plain []byte, rowID uuid.UUID) []byte {
	return s.aead.Seal(nil, nil, plain, rowID[:])
}

// Open decrypts a value sealed for rowID.
func (s *Sealer) Open(sealed []byte, rowID uuid.UUID) ([]byte, error) {
	b, err := s.aead.Open(nil, nil, sealed, rowID[:])
	if err != nil {
		return nil, fmt.Errorf("open sealed value: %w", err)
	}
	return b, nil
}
