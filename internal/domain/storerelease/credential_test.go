package storerelease

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/storeapi/storetest"
)

func TestCredentialsAreCheckedAndHinted(t *testing.T) {
	ctx := context.Background()
	sa := storetest.ServiceAccountJSON(t)
	c, err := CheckPlay(ctx, sa)
	if err != nil || c.Hint != "publisher@fake-project.iam.gserviceaccount.com" || string(c.Plain) != string(sa) {
		t.Fatalf("play = %q %v", c.Hint, err)
	}
	p8, _ := storetest.P8(t)
	k := AppStoreKey{IssuerID: "69a6de70-0000-47e3-e053-5b8c7c11a4d1", KeyID: "KEY123", P8: string(p8)}
	c, err = CheckAppStore(k)
	if err != nil || c.Hint != "key KEY123, issuer 69a6de70-0000-47e3-e053-5b8c7c11a4d1" || strings.Contains(c.Hint, "PRIVATE") {
		t.Fatalf("app store = %q %v", c.Hint, err)
	}
	if _, err := (Clients{}).OpenAppStore(c.Plain); err != nil {
		t.Fatalf("the stored App Store key does not open a client: %v", err)
	}

	for name, err := range map[string]error{
		"empty play key":    func() error { _, err := CheckPlay(ctx, nil); return err }(),
		"oauth client file": func() error { _, err := CheckPlay(ctx, []byte(`{"installed":{"client_id":"x"}}`)); return err }(),
		"huge play key":     func() error { _, err := CheckPlay(ctx, make([]byte, MaxCredentialBytes+1)); return err }(),
		"p8 as play key":    func() error { _, err := CheckPlay(ctx, p8); return err }(),
		"no issuer":         func() error { _, err := CheckAppStore(AppStoreKey{KeyID: "K", P8: string(p8)}); return err }(),
		"rsa key as p8": func() error {
			_, err := CheckAppStore(AppStoreKey{IssuerID: "i", KeyID: "K", P8: string(sa)})
			return err
		}(),
	} {
		if !errors.Is(err, ErrBadCredential) {
			t.Errorf("%s: err = %v, want ErrBadCredential", name, err)
		}
		if err != nil && (strings.Contains(err.Error(), "PRIVATE KEY") || strings.Contains(err.Error(), "MII")) {
			t.Errorf("%s: the error quotes the key: %v", name, err)
		}
	}
}

func TestStoredKeysOpenOnlyUnderTheStoreLabel(t *testing.T) {
	s, err := NewSealer("store-credentials-key-local-dev-only-0001")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewSealer("short"); err == nil {
		t.Fatal("a short key was accepted")
	}
	other, _ := NewSealer("store-credentials-key-local-dev-only-0002")
	sealed := s.Seal([]byte("key"), [16]byte{1})
	if _, err := other.Open(sealed, [16]byte{1}); err == nil {
		t.Fatal("another STORE_CREDENTIAL_KEY opened a stored key")
	}
}
