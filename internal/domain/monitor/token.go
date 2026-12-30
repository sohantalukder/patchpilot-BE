package monitor

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"time"

	"github.com/google/uuid"
)

// TokenLifetime is how long an installation token is valid after the day it was issued.
const TokenLifetime = 30 * 24 * time.Hour

const tokenPrefix = "ppmt_"

// Keys are ingest-api's secrets, each derived from one configured key so a
// token can never be replayed as a hash or the other way round.
type Keys struct {
	token, installation, user, limit []byte
}

// NewKeys derives the token, installation-hash and user-hash keys from master.
func NewKeys(master []byte) Keys {
	derive := func(label string) []byte {
		m := hmac.New(sha256.New, master)
		m.Write([]byte("monitor-v1 " + label))
		return m.Sum(nil)
	}
	return Keys{token: derive("token"), installation: derive("installation"), user: derive("user"), limit: derive("limit")}
}

func (k Keys) mac(key []byte, parts ...string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(strings.Join(parts, "|")))
	return m.Sum(nil)
}

// InstallationHash is the keyed hash monitoring stores instead of the
// installation ID, so its rows don't join to billing rows by ID (ADR-0036 §26).
func (k Keys) InstallationHash(org uuid.UUID, installation string) []byte {
	return k.mac(k.installation, org.String(), installation)[:16]
}

// UserHash is the keyed hash per organization stored for a record's user ID.
func (k Keys) UserHash(org uuid.UUID, user string) string {
	return hex.EncodeToString(k.mac(k.user, org.String(), user)[:16])
}

// LimitKey is the keyed hash rate limits use for a client address or
// installation, so Valkey never holds one in a form that can be reversed (ADR-0036 §23).
func (k Keys) LimitKey(s string) string {
	return hex.EncodeToString(k.mac(k.limit, s)[:16])
}

// Token is what an installation token says once its MAC has checked out.
type Token struct {
	Org, App             uuid.UUID
	Installation         string
	FirstSeen, IssuedDay time.Time
}

const day = "2006-01-02"

// Issue makes a token for t.
func (k Keys) Issue(t Token) string {
	payload := strings.Join([]string{t.Org.String(), t.App.String(), t.Installation, t.FirstSeen.Format(day), t.IssuedDay.Format(day)}, "|")
	enc := base64.RawURLEncoding
	return tokenPrefix + enc.EncodeToString([]byte(payload)) + "." + enc.EncodeToString(k.mac(k.token, payload))
}

// Verify returns the token's contents when s carries a valid MAC, names org,
// app and installation, and was issued no more than TokenLifetime before now.
func (k Keys) Verify(s string, org, app uuid.UUID, installation string, now time.Time) (Token, bool) {
	body, ok := strings.CutPrefix(s, tokenPrefix)
	if !ok {
		return Token{}, false
	}
	p64, m64, ok := strings.Cut(body, ".")
	if !ok {
		return Token{}, false
	}
	enc := base64.RawURLEncoding
	payload, err1 := enc.DecodeString(p64)
	mac, err2 := enc.DecodeString(m64)
	if err1 != nil || err2 != nil || !hmac.Equal(mac, k.mac(k.token, string(payload))) {
		return Token{}, false
	}
	f := strings.Split(string(payload), "|")
	if len(f) != 5 || f[0] != org.String() || f[1] != app.String() || f[2] != installation {
		return Token{}, false
	}
	first, err1 := time.Parse(day, f[3])
	issued, err2 := time.Parse(day, f[4])
	if err1 != nil || err2 != nil || now.After(issued.Add(TokenLifetime)) {
		return Token{}, false
	}
	return Token{Org: org, App: app, Installation: installation, FirstSeen: first, IssuedDay: issued}, true
}
