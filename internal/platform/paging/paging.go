// Package paging is the cursor paging and search every console list shares:
// pages are keyset (sort key, ID) so a page never skips or repeats a row while
// rows are added, tokens are opaque, and search is a literal substring match.
package paging

import (
	"encoding/base64"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// MaxSearch is the longest search accepted, in characters.
const MaxSearch = 100

// ErrInvalid means a page token or search was not acceptable; domains wrap it
// in their own invalid-argument error.
var ErrInvalid = errors.New("page token or search is not valid")

// Request is one page of a list.
type Request struct {
	Size   int32
	Token  string
	Search string
}

// Size is the page size: def when unset or out of 1..max.
func Size(n, def, max int32) int32 {
	if n <= 0 || n > max {
		return def
	}
	return n
}

// Pattern is the ILIKE pattern for a search: "" for none, else the trimmed
// text with LIKE wildcards made literal (Postgres's default escape is backslash).
func Pattern(search string) (string, error) {
	s := strings.TrimSpace(search)
	if s == "" {
		return "", nil
	}
	if utf8.RuneCountInString(s) > MaxSearch || !utf8.ValidString(s) {
		return "", ErrInvalid
	}
	return "%" + likeEscaper.Replace(s) + "%", nil
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// TimeToken is the token after a row sorted by (time, id): Unix microseconds
// (Postgres's precision) and the ID.
func TimeToken(t time.Time, id uuid.UUID) string {
	return encode(t.UTC().Format(time.RFC3339Nano), id)
}

// ParseTimeToken reverses TimeToken; ok is false for "" (the first page).
func ParseTimeToken(token string) (t time.Time, id uuid.UUID, ok bool, err error) {
	key, id, ok, err := decode(token)
	if !ok || err != nil {
		return time.Time{}, uuid.Nil, ok, err
	}
	t, err = time.Parse(time.RFC3339Nano, key)
	if err != nil {
		return time.Time{}, uuid.Nil, false, ErrInvalid
	}
	return t, id, true, nil
}

// TextToken is the token after a row sorted by (text, id), e.g. a name.
func TextToken(key string, id uuid.UUID) string { return encode(key, id) }

// ParseTextToken reverses TextToken; ok is false for "" (the first page).
func ParseTextToken(token string) (string, uuid.UUID, bool, error) { return decode(token) }

func encode(key string, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString(append(id[:], key...))
}

func decode(token string) (string, uuid.UUID, bool, error) {
	if token == "" {
		return "", uuid.Nil, false, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(b) < 16 || len(b) > 16+1024 || !utf8.Valid(b[16:]) {
		return "", uuid.Nil, false, ErrInvalid
	}
	id, _ := uuid.FromBytes(b[:16])
	return string(b[16:]), id, true, nil
}
