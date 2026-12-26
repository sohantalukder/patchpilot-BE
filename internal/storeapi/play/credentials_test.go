package play_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/storeapi/play"
	"github.com/sohantalukder/patchpilot/internal/storeapi/storetest"
)

func TestNewRefusesKeysThatAreNotServiceAccounts(t *testing.T) {
	good := map[string]string{}
	if err := json.Unmarshal(storetest.ServiceAccountJSON(t), &good); err != nil {
		t.Fatal(err)
	}
	with := func(k, v string) []byte {
		m := map[string]string{}
		for a, b := range good {
			m[a] = b
		}
		m[k] = v
		b, _ := json.Marshal(m)
		return b
	}
	for name, key := range map[string][]byte{
		"not JSON":        []byte("-----BEGIN PRIVATE KEY-----"),
		"OAuth client":    with("type", "authorized_user"),
		"no type":         with("type", ""),
		"no email":        with("client_email", ""),
		"broken key":      with("private_key", "-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n"),
		"EC key, not RSA": with("private_key", string(func() []byte { p, _ := storetest.P8(t); return p }())),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := play.New(context.Background(), key)
			if !errors.Is(err, play.ErrBadCredential) {
				t.Fatalf("err = %v, want ErrBadCredential", err)
			}
			if strings.Contains(err.Error(), "PRIVATE KEY") || strings.Contains(err.Error(), good["private_key"][40:80]) {
				t.Fatalf("error quotes the key: %v", err)
			}
		})
	}
}

func TestAccountIsTheServiceAccountEmail(t *testing.T) {
	c, _ := newClient(t)
	if c.Account() != "publisher@fake-project.iam.gserviceaccount.com" {
		t.Fatalf("Account() = %q", c.Account())
	}
}
