package opslog

import (
	"context"
	"log/slog"
)

// teeHandler writes each record to the next handler (stdout, as before) and
// queues it for ops.app_logs with secret-keyed attributes redacted.
type teeHandler struct {
	next      slog.Handler
	sink      *Sink
	requestID func(context.Context) string
	attrs     []slog.Attr
	group     string
}

// Tee returns next unchanged when sink is nil. requestID reads the request ID
// from a context (httpx.RequestID); records without one may carry a
// "request_id" attribute instead.
func Tee(next slog.Handler, sink *Sink, requestID func(context.Context) string) slog.Handler {
	if sink == nil {
		return next
	}
	return &teeHandler{next: next, sink: sink, requestID: requestID}
}

func (h *teeHandler) Enabled(ctx context.Context, l slog.Level) bool { return h.next.Enabled(ctx, l) }

func (h *teeHandler) Handle(ctx context.Context, r slog.Record) error {
	err := h.next.Handle(ctx, r)
	attrs := map[string]any{}
	add := func(a slog.Attr) {
		key := a.Key
		if h.group != "" {
			key = h.group + "." + key
		}
		attrs[key] = attrValue(a)
	}
	for _, a := range h.attrs {
		add(a)
	}
	r.Attrs(func(a slog.Attr) bool { add(a); return true })
	id := ""
	if h.requestID != nil {
		id = h.requestID(ctx)
	}
	if v, ok := attrs["request_id"].(string); ok && id == "" {
		id = v
	}
	delete(attrs, "service")
	h.sink.Log(Log{At: r.Time, Level: levelName(r.Level), Message: maskValues(r.Message), Attrs: attrs, RequestID: id})
	return err
}

func (h *teeHandler) WithAttrs(as []slog.Attr) slog.Handler {
	c := *h
	c.next = h.next.WithAttrs(as)
	c.attrs = append(append([]slog.Attr{}, h.attrs...), as...)
	return &c
}

func (h *teeHandler) WithGroup(name string) slog.Handler {
	c := *h
	c.next = h.next.WithGroup(name)
	if c.group != "" {
		name = c.group + "." + name
	}
	c.group = name
	return &c
}

func attrValue(a slog.Attr) any {
	if secretKey(a.Key) {
		return redacted
	}
	v := a.Value.Resolve()
	switch v.Kind() {
	case slog.KindGroup:
		out := map[string]any{}
		for _, g := range v.Group() {
			out[g.Key] = attrValue(g)
		}
		return out
	case slog.KindString:
		return maskValues(v.String())
	case slog.KindAny:
		if e, ok := v.Any().(error); ok {
			return maskValues(e.Error())
		}
		return v.Any()
	default:
		return v.Any()
	}
}

func levelName(l slog.Level) string {
	switch {
	case l >= slog.LevelError:
		return "ERROR"
	case l >= slog.LevelWarn:
		return "WARN"
	case l >= slog.LevelInfo:
		return "INFO"
	default:
		return "DEBUG"
	}
}
