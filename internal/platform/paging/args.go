package paging

import (
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// TimeArgs is a (time, id) page token as query arguments: both null on the first page.
func TimeArgs(token string) (pgtype.Timestamptz, uuid.NullUUID, error) {
	t, id, ok, err := ParseTimeToken(token)
	return pgtype.Timestamptz{Time: t, Valid: ok}, uuid.NullUUID{UUID: id, Valid: ok}, err
}

// TextArgs is a (text, id) page token as query arguments: both null on the first page.
func TextArgs(token string) (pgtype.Text, uuid.NullUUID, error) {
	s, id, ok, err := ParseTextToken(token)
	return pgtype.Text{String: s, Valid: ok}, uuid.NullUUID{UUID: id, Valid: ok}, err
}

// IntArgs is an integer page token as a query argument: null on the first page.
func IntArgs(token string) (pgtype.Int8, error) {
	n, ok, err := ParseIntToken(token)
	return pgtype.Int8{Int64: n, Valid: ok}, err
}

// TimeTextArgs is a (time, text) page token as query arguments: both null on the first page.
func TimeTextArgs(token string) (pgtype.Timestamptz, pgtype.Text, error) {
	t, s, ok, err := ParseTimeTextToken(token)
	return pgtype.Timestamptz{Time: t, Valid: ok}, pgtype.Text{String: s, Valid: ok}, err
}

// Trim cuts rows fetched with limit+1 to the page and returns the token after
// its last row, or "" when nothing follows.
func Trim[T any](rows []T, limit int32, token func(T) string) ([]T, string) {
	if len(rows) <= int(limit) {
		return rows, ""
	}
	rows = rows[:limit]
	return rows, token(rows[len(rows)-1])
}
