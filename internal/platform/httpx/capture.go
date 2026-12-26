package httpx

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/platform/opslog"
)

// uncaptured paths are probes and docs, which would bury real traffic.
var uncaptured = map[string]bool{"/healthz": true, "/readyz": true, "/openapi.yaml": true, "/docs": true}

// capture records every request and its response in ops.request_logs
// (ADR-0022): redacted headers, query and bodies (when the sink keeps
// bodies), status, timing, actor and organization. A nil sink does nothing.
func capture(sink *opslog.Sink) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if sink == nil {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if uncaptured[r.URL.Path] {
				next.ServeHTTP(w, r)
				return
			}
			start := time.Now()
			ctx := opslog.WithTags(r.Context())
			in := &capped{}
			if sink.Full() && r.Body != nil {
				r.Body = teeBody{r.Body, in}
			}
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			out := &capped{}
			if sink.Full() {
				ww.Tee(out)
			}
			next.ServeHTTP(ww, r.WithContext(ctx))

			rec := opslog.Request{At: start, RequestID: RequestID(ctx), Method: r.Method, Path: r.URL.Path, Query: opslog.Query(r.URL.RawQuery),
				UserAgent: r.UserAgent(), Status: ww.Status(), Duration: time.Since(start), Headers: opslog.Headers(r.Header),
				RequestBytes: in.total, ResponseBytes: int64(ww.BytesWritten())}
			if rec.Status == 0 {
				rec.Status = http.StatusOK
			}
			rec.ActorType, rec.ActorID, rec.OrgID = opslog.Tags(ctx)
			if sink.Full() {
				var t1, t2 bool
				reqBytes, reqTotal := decoded(r.Header.Get("Content-Encoding"), in)
				respBytes, respTotal := decoded(ww.Header().Get("Content-Encoding"), out)
				if !opslog.RequestBodyOmitted(ctx) {
					rec.RequestBody, t1 = opslog.Body(r.Header.Get("Content-Type"), reqBytes, reqTotal)
				}
				if !opslog.ResponseBodyOmitted(ctx) {
					rec.ResponseBody, t2 = opslog.Body(ww.Header().Get("Content-Type"), respBytes, respTotal)
				}
				rec.Truncated = t1 || t2
			}
			if rec.OrgID == uuid.Nil {
				rec.OrgID = orgFromBody(in.buf.Bytes())
			}
			sink.Request(rec)
		})
	}
}

// decoded undoes gzip (Connect compresses larger messages) so the body can be
// redacted and read; a body cut before its end can't be inflated and is kept
// as binary.
func decoded(encoding string, c *capped) ([]byte, int64) {
	if !strings.EqualFold(strings.TrimSpace(encoding), "gzip") || c.buf.Len() == 0 {
		return c.buf.Bytes(), c.total
	}
	if c.total > int64(c.buf.Len()) {
		return []byte{0}, c.total
	}
	zr, err := gzip.NewReader(bytes.NewReader(c.buf.Bytes()))
	if err != nil {
		return []byte{0}, c.total
	}
	defer func() { _ = zr.Close() }()
	plain := &capped{}
	if _, err := io.Copy(plain, io.LimitReader(zr, 16<<20)); err != nil {
		return []byte{0}, c.total
	}
	return plain.buf.Bytes(), plain.total
}

// capped keeps the first opslog.MaxBody bytes written and counts all of them.
type capped struct {
	buf   bytes.Buffer
	total int64
}

func (c *capped) Write(p []byte) (int, error) {
	c.total += int64(len(p))
	if room := opslog.MaxBody - c.buf.Len(); room > 0 {
		if len(p) < room {
			room = len(p)
		}
		c.buf.Write(p[:room])
	}
	return len(p), nil
}

type teeBody struct {
	io.ReadCloser
	copy *capped
}

func (t teeBody) Read(p []byte) (int, error) {
	n, err := t.ReadCloser.Read(p)
	_, _ = t.copy.Write(p[:n])
	return n, err
}

// orgFromBody reads the organization from an RPC request body, so logs can
// be searched by organization without every handler tagging it.
func orgFromBody(b []byte) uuid.UUID {
	if len(b) == 0 || b[0] != '{' {
		return uuid.Nil
	}
	var v struct {
		OrganizationID string `json:"organizationId"`
	}
	if json.Unmarshal(b, &v) != nil {
		return uuid.Nil
	}
	id, err := uuid.Parse(v.OrganizationID)
	if err != nil {
		return uuid.Nil
	}
	return id
}
