package identity

import (
	"bytes"
	"testing"
)

func TestNewSecretIsLongAndUnique(t *testing.T) {
	a, b := newSecret(), newSecret()
	if len(a) != 43 || a == b {
		t.Fatalf("secrets %q, %q: want two distinct 43-character values", a, b)
	}
}

func TestHashSecretIsStableAndNotTheSecret(t *testing.T) {
	s := newSecret()
	h := hashSecret(s)
	if len(h) != 32 || !bytes.Equal(h, hashSecret(s)) || bytes.Contains(h, []byte(s)) {
		t.Fatal("hashSecret must be a stable 32-byte digest that does not contain the secret")
	}
}
