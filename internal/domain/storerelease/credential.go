package storerelease

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/sohantalukder/patchpilot/internal/platform/sealing"
	"github.com/sohantalukder/patchpilot/internal/storeapi/appstore"
	"github.com/sohantalukder/patchpilot/internal/storeapi/play"
)

// sealLabel is the HKDF label of stored store keys. It must never change:
// keys sealed under it are in the database.
const sealLabel = "patchpilot store credentials v1"

// MaxCredentialBytes bounds a key file; real ones are about 2.4 KB.
const MaxCredentialBytes = 8 << 10

// ErrBadCredential means the key isn't a usable Play service account key or
// App Store Connect team key. Its text never quotes the key.
var ErrBadCredential = errors.New("invalid store key")

// NewSealer derives the store key sealer from STORE_CREDENTIAL_KEY.
func NewSealer(key string, previous ...string) (*sealing.Sealer, error) {
	return sealing.New(key, sealLabel, previous...)
}

// AppStoreKey is an App Store Connect team API key, stored as this JSON.
type AppStoreKey struct {
	IssuerID string `json:"issuerId"`
	KeyID    string `json:"keyId"`
	P8       string `json:"p8"`
}

// Credential is a checked key, ready to seal: Plain is what gets sealed,
// Hint the part that is safe to show again.
type Credential struct {
	Plain []byte
	Hint  string
}

// CheckPlay parses a Play service account key file with the store client,
// with no network call, and hints with the service account email.
func CheckPlay(ctx context.Context, keyFile []byte) (Credential, error) {
	if len(keyFile) == 0 || len(keyFile) > MaxCredentialBytes {
		return Credential{}, fmt.Errorf("%w: a Play service account key file is 1 byte to 8 KiB", ErrBadCredential)
	}
	c, err := play.New(ctx, keyFile)
	if err != nil {
		return Credential{}, fmt.Errorf("%w: %w", ErrBadCredential, err)
	}
	return Credential{Plain: keyFile, Hint: clip(c.Account(), 200)}, nil
}

// CheckAppStore parses an App Store Connect key with the store client and
// hints with the key ID and issuer.
func CheckAppStore(k AppStoreKey) (Credential, error) {
	if len(k.P8) > MaxCredentialBytes || len(k.IssuerID) > 64 || len(k.KeyID) > 64 {
		return Credential{}, fmt.Errorf("%w: the issuer ID, key ID or .p8 file is too long", ErrBadCredential)
	}
	if _, err := appstore.New(k.IssuerID, k.KeyID, []byte(k.P8)); err != nil {
		return Credential{}, fmt.Errorf("%w: %w", ErrBadCredential, err)
	}
	plain, err := json.Marshal(k)
	if err != nil {
		return Credential{}, err
	}
	return Credential{Plain: plain, Hint: clip("key "+k.KeyID+", issuer "+k.IssuerID, 200)}, nil
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
