package webhooks

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestSecretsAreSealedPerEndpoint(t *testing.T) {
	if _, err := NewSealer("too-short"); err == nil {
		t.Fatal("a short key was accepted")
	}
	s, err := NewSealer("webhook-secrets-key-local-dev-only-0001")
	if err != nil {
		t.Fatal(err)
	}
	secret := NewSecret()
	if !strings.HasPrefix(secret, SecretPrefix) || len(secret) != len(SecretPrefix)+43 || NewSecret() == secret {
		t.Fatalf("secret %q: want the prefix, 32 random bytes in base64url, and a new one each time", secret)
	}
	a, b := uuid.New(), uuid.New()
	sealed := s.Seal(secret, a)
	if strings.Contains(string(sealed), secret[len(SecretPrefix):]) {
		t.Fatal("the sealed value contains the secret")
	}
	if got, err := s.Open(sealed, a); err != nil || got != secret {
		t.Fatalf("open = %q %v", got, err)
	}
	if _, err := s.Open(sealed, b); err == nil {
		t.Fatal("a secret sealed for one endpoint opened for another")
	}
	other, _ := NewSealer("webhook-secrets-key-local-dev-only-0002")
	if _, err := other.Open(sealed, a); err == nil {
		t.Fatal("another key opened the secret")
	}
}

func TestEventTypes(t *testing.T) {
	got, err := EventTypes([]string{QuotaThreshold, DeploymentPaused, QuotaThreshold})
	if err != nil || strings.Join(got, ",") != "deployment.paused,quota.threshold" {
		t.Fatalf("types = %v %v, want each once in display order", got, err)
	}
	for _, in := range [][]string{nil, {Test}, {"deployment.deleted"}} {
		if _, err := EventTypes(in); err == nil {
			t.Errorf("%v was accepted", in)
		}
	}
}
