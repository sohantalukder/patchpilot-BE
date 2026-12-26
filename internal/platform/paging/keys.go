package paging

import (
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// IntToken is the token after a row sorted by an integer key alone, e.g. a
// job ID or a revision number.
func IntToken(n int64) string { return encode(strconv.FormatInt(n, 10), uuid.Nil) }

// ParseIntToken reverses IntToken; ok is false for "" (the first page).
func ParseIntToken(token string) (int64, bool, error) {
	key, _, ok, err := decode(token)
	if !ok || err != nil {
		return 0, ok, err
	}
	n, err := strconv.ParseInt(key, 10, 64)
	if err != nil {
		return 0, false, ErrInvalid
	}
	return n, true, nil
}

// TimeTextToken is the token after a row sorted by (time, text) where the text
// is the row's unique key, e.g. a crash fingerprint or a billing event ID.
func TimeTextToken(t time.Time, key string) string {
	return encode(t.UTC().Format(time.RFC3339Nano)+" "+key, uuid.Nil)
}

// ParseTimeTextToken reverses TimeTextToken; ok is false for "" (the first page).
func ParseTimeTextToken(token string) (time.Time, string, bool, error) {
	raw, _, ok, err := decode(token)
	if !ok || err != nil {
		return time.Time{}, "", ok, err
	}
	ts, key, found := strings.Cut(raw, " ")
	t, perr := time.Parse(time.RFC3339Nano, ts)
	if !found || perr != nil {
		return time.Time{}, "", false, ErrInvalid
	}
	return t, key, true, nil
}
