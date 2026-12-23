package logging

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestNewRedactsSensitiveKeys(t *testing.T) {
	var buf bytes.Buffer
	log := New(&buf, slog.LevelInfo, "test")
	log.Info("x",
		"database_url", "postgres://u:pw1@h/db",
		"Authorization", "Bearer tok2",
		slog.Group("req", "session_id", "sess3", "path", "/healthz"),
		"api_key", "key4",
	)
	out := buf.String()
	for _, leaked := range []string{"pw1", "tok2", "sess3", "key4"} {
		if strings.Contains(out, leaked) {
			t.Errorf("log leaked %q: %s", leaked, out)
		}
	}
	if !strings.Contains(out, "/healthz") || !strings.Contains(out, `"service":"test"`) {
		t.Errorf("non-sensitive fields missing: %s", out)
	}
}
