package sealing

import (
	"bytes"
	"testing"

	"github.com/google/uuid"
)

const localKey = "webhook-secrets-key-local-dev-only-0001"

func TestValuesAreBoundToRowLabelAndKey(t *testing.T) {
	if _, err := New("too-short", "x"); err == nil {
		t.Fatal("a short key was accepted")
	}
	if _, err := New(localKey, ""); err == nil {
		t.Fatal("an empty label was accepted")
	}
	s, err := New(localKey, "patchpilot test v1")
	if err != nil {
		t.Fatal(err)
	}
	plain := []byte(`{"private_key":"secret material"}`)
	a, b := uuid.New(), uuid.New()
	sealed := s.Seal(plain, a)
	if bytes.Contains(sealed, []byte("secret material")) {
		t.Fatal("the sealed value contains the plaintext")
	}
	if got, err := s.Open(sealed, a); err != nil || !bytes.Equal(got, plain) {
		t.Fatalf("open = %q %v", got, err)
	}
	if _, err := s.Open(sealed, b); err == nil {
		t.Fatal("a value sealed for one row opened for another")
	}
	otherLabel, _ := New(localKey, "patchpilot other v1")
	if _, err := otherLabel.Open(sealed, a); err == nil {
		t.Fatal("a value sealed under one label opened under another")
	}
	otherKey, _ := New("webhook-secrets-key-local-dev-only-0002", "patchpilot test v1")
	if _, err := otherKey.Open(sealed, a); err == nil {
		t.Fatal("another key opened the value")
	}
}

func TestRotationOpensOldValuesAndSealsUnderTheNewKey(t *testing.T) {
	const label, newKey = "patchpilot test v1", "webhook-secrets-key-local-dev-only-0002"
	row := uuid.New()
	old, err := New(localKey, label)
	if err != nil {
		t.Fatal(err)
	}
	sealedOld := old.Seal([]byte("secret"), row)
	if _, err := New(newKey, label, newKey); err == nil {
		t.Fatal("a previous key equal to the current one was accepted")
	}
	if _, err := New(newKey, label, "short"); err == nil {
		t.Fatal("a short previous key was accepted")
	}
	s, err := New(newKey, label, "", localKey)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Rotating() {
		t.Fatal("not rotating with a previous key")
	}
	if s.Current(sealedOld, row) {
		t.Fatal("an old value counts as current")
	}
	if b, err := s.Open(sealedOld, row); err != nil || string(b) != "secret" {
		t.Fatalf("old value: %q %v", b, err)
	}
	if _, err := s.Open(sealedOld, uuid.New()); err == nil {
		t.Fatal("an old value opened for another row")
	}
	sealedNew := s.Seal([]byte("secret"), row)
	if !s.Current(sealedNew, row) {
		t.Fatal("a new value is not current")
	}
	if _, err := old.Open(sealedNew, row); err == nil {
		t.Fatal("a new value opened under the old key")
	}
	after, _ := New(newKey, label)
	if after.Rotating() || (*Sealer)(nil).Rotating() {
		t.Fatal("rotating without a previous key")
	}
	if _, err := after.Open(sealedOld, row); err == nil {
		t.Fatal("an old value opened once the previous key was removed")
	}
}
