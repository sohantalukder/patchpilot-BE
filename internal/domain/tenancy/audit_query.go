package tenancy

import (
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// AuditQuery is one page of the activity log.
type AuditQuery struct {
	// PageSize is 1 to 200 (default 100).
	PageSize int32
	// PageToken continues after the previous page's last event ("" for the newest).
	PageToken string
	// Search matches who acted or what happened, in words (part of either, any case).
	Search string
}

// AuditPage is a page of events, newest first, and the token for the next one ("" at the end).
type AuditPage struct {
	Events        []AuditEvent
	NextPageToken string
}

// likeEscaper makes a search string literal inside a LIKE pattern (Postgres's default escape is backslash).
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// auditCursor is the opaque page token after an event: its time (Unix
// microseconds, Postgres's precision) and ID.
func auditCursor(t time.Time, id uuid.UUID) string {
	b := binary.BigEndian.AppendUint64(nil, uint64(t.UnixMicro()))
	return base64.RawURLEncoding.EncodeToString(append(b, id[:]...))
}

func parseAuditCursor(token string) (time.Time, uuid.UUID, error) {
	b, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(b) != 24 {
		return time.Time{}, uuid.Nil, fmt.Errorf("%w: page token is not valid", ErrInvalidArgument)
	}
	id, _ := uuid.FromBytes(b[8:])
	return time.UnixMicro(int64(binary.BigEndian.Uint64(b[:8]))), id, nil
}
