package monitor

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"math"
	"regexp"
	"strings"
)

// TraceRef is the span open when a log or an error was written (since U5, ADR-0045).
type TraceRef struct {
	TraceID string `json:"traceId"`
	SpanID  string `json:"spanId"`
}

// Span is one timed piece of work in a trace (since U5, ADR-0045).
type Span struct {
	common
	TraceID      string                    `json:"traceId"`
	SpanID       string                    `json:"spanId"`
	ParentSpanID string                    `json:"parentSpanId,omitzero"`
	Op           string                    `json:"op"`
	Description  string                    `json:"description"`
	DurationMs   *int64                    `json:"durationMs"`
	Status       string                    `json:"status"`
	RawData      map[string]jsontext.Value `json:"data,omitzero"`
	// Data holds the known data members that passed their checks.
	Data map[string]any `json:"-"`
}

var (
	traceIDPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)
	spanIDPattern  = regexp.MustCompile(`^[0-9a-f]{16}$`)
	hostPattern    = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,62}\.)*[a-z0-9-]{1,63}$|^\[[0-9a-f:]+\]$`)
	spanOps        = map[string]bool{"ui.load": true, "ui.action": true, "http.client": true, "app.start.cold": true, "app.start.warm": true, "custom": true}
	spanStatuses   = map[string]bool{"ok": true, "error": true, "cancelled": true, "deadline_exceeded": true}
	httpMethods    = map[string]bool{"GET": true, "HEAD": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true, "OPTIONS": true}
)

// maxSpanMs is the longest span: an hour.
const maxSpanMs = 3_600_000

func traceID(s string) bool { return traceIDPattern.MatchString(s) && strings.Trim(s, "0") != "" }
func spanID(s string) bool  { return spanIDPattern.MatchString(s) && strings.Trim(s, "0") != "" }

// valid reports whether a trace reference names a real trace and span; nil is valid.
func (t *TraceRef) valid() bool { return t == nil || (traceID(t.TraceID) && spanID(t.SpanID)) }

func (s *Span) check() bool {
	if !traceID(s.TraceID) || !spanID(s.SpanID) || (s.ParentSpanID != "" && (!spanID(s.ParentSpanID) || s.ParentSpanID == s.SpanID)) ||
		!spanOps[s.Op] || !spanStatuses[s.Status] || s.DurationMs == nil || *s.DurationMs < 0 || *s.DurationMs > maxSpanMs {
		return false
	}
	if s.Description = redactText(clean(s.Description, 200)); s.Description == "" {
		return false
	}
	for k, v := range s.RawData {
		switch k {
		case "http.method":
			var m string
			if v.Kind() == '"' && json.Unmarshal(v, &m) == nil && httpMethods[m] {
				s.setData(k, m)
			}
		case "http.status_code":
			var n float64
			if v.Kind() == '0' && json.Unmarshal(v, &n) == nil && n >= 100 && n <= 599 && n == math.Trunc(n) {
				s.setData(k, n)
			}
		case "http.host":
			var h string
			if v.Kind() == '"' && json.Unmarshal(v, &h) == nil && len(h) <= 255 && hostPattern.MatchString(strings.ToLower(h)) {
				s.setData(k, strings.ToLower(h))
			}
		case FramesTotal, FramesSlow, FramesFrozen:
			var n float64
			if s.Op == "ui.load" && v.Kind() == '0' && json.Unmarshal(v, &n) == nil && n >= 0 && n <= maxFrames && n == math.Trunc(n) {
				s.setData(k, n)
			}
		}
	}
	s.RawData = nil
	// Frame counts stay only as a consistent set (ADR-0050 §2).
	total, t := s.Data[FramesTotal].(float64)
	slow, sl := s.Data[FramesSlow].(float64)
	frozen, f := s.Data[FramesFrozen].(float64)
	if (t || sl || f) && !(t && sl && f && slow <= total && frozen <= total) {
		delete(s.Data, FramesTotal)
		delete(s.Data, FramesSlow)
		delete(s.Data, FramesFrozen)
	}
	return true
}

// Frame count members of a ui.load span's data (ADR-0050 §2).
const (
	FramesTotal  = "frames.total"
	FramesSlow   = "frames.slow"
	FramesFrozen = "frames.frozen"
	// maxFrames is the most frames a screen can report: an hour at 240 Hz.
	maxFrames = 864_000
)

func (s *Span) setData(k string, v any) {
	if s.Data == nil {
		s.Data = map[string]any{}
	}
	s.Data[k] = v
}
