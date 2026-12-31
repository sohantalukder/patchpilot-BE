package monitor

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestToken(t *testing.T) {
	k := NewKeys([]byte("monitor-key-local-dev-only-000000001"))
	org, app := uuid.New(), uuid.New()
	first := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	issued := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	tok := k.Issue(Token{Org: org, App: app, Installation: "install-0001", FirstSeen: first, IssuedDay: issued})
	now := issued.Add(5 * 24 * time.Hour)

	got, ok := k.Verify(tok, org, app, "install-0001", now)
	if !ok || !got.FirstSeen.Equal(first) || !got.IssuedDay.Equal(issued) {
		t.Fatalf("Verify = %+v, %v; want the issued token", got, ok)
	}
	for name, c := range map[string]struct {
		tok          string
		installation string
		now          time.Time
		keys         Keys
	}{
		"other installation": {tok, "install-0002", now, k},
		"expired":            {tok, "install-0001", issued.Add(TokenLifetime + time.Hour), k},
		"other key":          {tok, "install-0001", now, NewKeys([]byte("another-key-local-dev-only-0000000001"))},
		"tampered payload":   {strings.Replace(tok, "ppmt_", "ppmt_A", 1), "install-0001", now, k},
		"no prefix":          {strings.TrimPrefix(tok, "ppmt_"), "install-0001", now, k},
		"empty":              {"", "install-0001", now, k},
	} {
		if _, ok := c.keys.Verify(c.tok, org, app, c.installation, c.now); ok {
			t.Errorf("%s: verified, want refused", name)
		}
	}
	if _, ok := k.Verify(tok, uuid.New(), app, "install-0001", now); ok {
		t.Error("another organization's token verified")
	}
	if p, ok := k.Parse(tok, now); !ok || p.Org != org || p.App != app || p.Installation != "install-0001" {
		t.Errorf("Parse = %+v, %v; want the token's organization, app and installation", p, ok)
	}
	if _, ok := k.Parse(strings.Replace(tok, "ppmt_", "ppmt_A", 1), now); ok {
		t.Error("Parse accepted a tampered token")
	}
	if string(k.InstallationHash(org, "install-0001")) == string(k.InstallationHash(uuid.New(), "install-0001")) {
		t.Error("installation hash doesn't depend on the organization")
	}
}
