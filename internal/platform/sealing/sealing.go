// Package sealing encrypts secrets at rest that the server must read back:
// alert webhook signing secrets (ADR-0026) and stored store credentials
// (ADR-0031). AES-256-GCM with a random nonce, under a key derived from a
// configured secret with HKDF-SHA256 and a label per use, so one use's
// sealed values never open under another's. Each value is bound to its row ID.
// Previous keys open values but never seal, so a key can be rotated while old
// values are re-sealed (docs/ops/key-rotation.md).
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
type Sealer struct {
	aead     cipher.AEAD
	previous []cipher.AEAD
}

// New derives the AES key for label from key (at least MinKeyLen characters).
// Values sealed under any of previous still open; empty entries are skipped.
func New(key, label string, previous ...string) (*Sealer, error) {
	if label == "" {
		return nil, errors.New("a sealing label is required")
	}
	aead, err := derive(key, label)
	if err != nil {
		return nil, err
	}
	s := &Sealer{aead: aead}
	for _, p := range previous {
		if p == "" {
			continue
		}
		if p == key {
			return nil, errors.New("the previous sealing key equals the current one")
		}
		old, err := derive(p, label)
		if err != nil {
			return nil, fmt.Errorf("previous key: %w", err)
		}
		s.previous = append(s.previous, old)
	}
	return s, nil
}

func derive(key, label string) (cipher.AEAD, error) {
	if len(key) < MinKeyLen {
		return nil, fmt.Errorf("the sealing key must be at least %d characters", MinKeyLen)
	}
	k, err := hkdf.Key(sha256.New, []byte(key), nil, label, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// Rotating reports whether a previous key is configured; false for a nil Sealer.
func (s *Sealer) Rotating() bool { return s != nil && len(s.previous) > 0 }

// Current reports whether sealed opens under the current key.
func (s *Sealer) Current(sealed []byte, rowID uuid.UUID) bool {
	_, err := s.aead.Open(nil, nil, sealed, rowID[:])
	return err == nil
}

// Seal encrypts plain for one row; the row ID is bound as additional data,
// so a sealed value copied to another row won't open.
func (s *Sealer) Seal(plain []byte, rowID uuid.UUID) []byte {
	return s.aead.Seal(nil, nil, plain, rowID[:])
}

// Open decrypts a value sealed for rowID under the current or a previous key.
func (s *Sealer) Open(sealed []byte, rowID uuid.UUID) ([]byte, error) {
	b, err := s.aead.Open(nil, nil, sealed, rowID[:])
	for _, old := range s.previous {
		if err == nil {
			break
		}
		b, err = old.Open(nil, nil, sealed, rowID[:])
	}
	if err != nil {
		return nil, fmt.Errorf("open sealed value: %w", err)
	}
	return b, nil
}
