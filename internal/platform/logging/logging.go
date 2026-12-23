// Package logging builds the structured JSON logger every binary uses.
package logging

import (
	"io"
	"log/slog"
	"strings"
)

// sensitiveKeyParts marks attribute keys whose values are never written to logs.
var sensitiveKeyParts = []string{"password", "passwd", "secret", "token", "authorization", "cookie", "session", "dsn", "database_url", "api_key", "private_key"}

// New returns a JSON logger that redacts attributes with secret-like keys.
func New(w io.Writer, level slog.Level, service string) *slog.Logger {
	h := slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level, ReplaceAttr: redact})
	return slog.New(h).With("service", service)
}

func redact(_ []string, a slog.Attr) slog.Attr {
	key := strings.ToLower(a.Key)
	for _, part := range sensitiveKeyParts {
		if strings.Contains(key, part) {
			return slog.String(a.Key, "[REDACTED]")
		}
	}
	return a
}
