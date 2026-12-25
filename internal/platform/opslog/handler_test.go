package opslog

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestTeeKeepsStdoutAndQueuesRedactedRecords(t *testing.T) {
	w := &fakeWriter{}
	s := newSink(w, "admin-api", true, &bytes.Buffer{})
	_ = s.Start(context.Background())
	var out bytes.Buffer
	log := slog.New(Tee(slog.NewJSONHandler(&out, nil), s, func(context.Context) string { return "req-1" })).With("service", "admin-api")
	log.Info("signed in", "email", "a@example.test", "session_token", "abc", "err", errors.New("bad ppat_abcdefghijklmnop"))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.Stop(ctx)

	if !strings.Contains(out.String(), "signed in") {
		t.Fatalf("stdout lost the record: %s", out.String())
	}
	if w.count() != 1 {
		t.Fatalf("queued %d records, want 1", w.count())
	}
	l := w.batches[0][0].(Log)
	if l.RequestID != "req-1" || l.Level != "INFO" || l.Attrs["email"] != "a@example.test" || l.Attrs["session_token"] != redacted {
		t.Fatalf("log = %+v", l)
	}
	if strings.Contains(l.Attrs["err"].(string), "ppat_") {
		t.Fatalf("token in error kept: %v", l.Attrs["err"])
	}
	if _, ok := l.Attrs["service"]; ok {
		t.Fatal("service attribute duplicated")
	}
}
