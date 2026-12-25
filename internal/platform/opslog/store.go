package opslog

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// New returns a sink writing to pool for service; full keeps bodies.
func New(pool *pgxpool.Pool, service string, full bool, stderr io.Writer) *Sink {
	return newSink(pgWriter{pool}, service, full, stderr)
}

type pgWriter struct{ pool *pgxpool.Pool }

func (p pgWriter) write(ctx context.Context, service string, batch []any) error {
	var reqs, logs, crashes [][]any
	for _, rec := range batch {
		switch r := rec.(type) {
		case Request:
			reqs = append(reqs, []any{r.At, service, clip(r.RequestID, 64), clip(r.Method, 10), clip(r.Path, 2048), clip(r.Query, 4096), r.Status,
				int(r.Duration / time.Millisecond), r.ActorType, nullID(r.ActorID), nullID(r.OrgID), clip(r.UserAgent, 512), jsonOf(r.Headers),
				r.RequestBody, r.ResponseBody, r.RequestBytes, r.ResponseBytes, r.Truncated})
		case Log:
			logs = append(logs, []any{r.At, service, r.Level, clip(r.Message, 4096), jsonOf(r.Attrs), clip(r.RequestID, 64)})
		case Crash:
			svc := r.Service
			if svc == "" {
				svc = service
			}
			crashes = append(crashes, []any{r.At, r.Source, clip(svc, 40), clip(r.Message, 4096), clip(r.Stack, 32768), Fingerprint(r.Message, r.Stack),
				clip(r.RequestID, 64), clip(r.URL, 2048), clip(r.UserAgent, 512), clip(r.Release, 64)})
		}
	}
	var errs []error
	copyInto := func(table string, cols []string, rows [][]any) {
		if len(rows) == 0 {
			return
		}
		if _, err := p.pool.CopyFrom(ctx, pgx.Identifier{"ops", table}, cols, pgx.CopyFromRows(rows)); err != nil {
			errs = append(errs, err)
		}
	}
	copyInto("request_logs", []string{"occurred_at", "service", "request_id", "method", "path", "query", "status", "duration_ms", "actor_type", "actor_id",
		"org_id", "user_agent", "request_headers", "request_body", "response_body", "request_bytes", "response_bytes", "truncated"}, reqs)
	copyInto("app_logs", []string{"occurred_at", "service", "level", "message", "attrs", "request_id"}, logs)
	copyInto("crashes", []string{"occurred_at", "source", "service", "message", "stack", "fingerprint", "request_id", "url", "user_agent", "release"}, crashes)
	return errors.Join(errs...)
}

func nullID(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id
}
