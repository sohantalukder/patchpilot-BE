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
