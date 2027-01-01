package monitor

import (
	"fmt"
	"sort"
)

// Performance issue types and their thresholds (ADR-0050 §4).
const (
	PerfFrozenFrames = "FrozenFrames"
	PerfSlowStart    = "SlowColdStart"
	PerfRepeatedHTTP = "RepeatedHttpCall"
	// MechanismPerformance marks an error the server made from spans; an SDK can't send it.
	MechanismPerformance = "performance"

	slowStartMs     = 5_000
	repeatedCallMin = 5
)

// Finding is a performance issue found in a batch's spans: the span it is about (by index into the caller's list),
// its type, a message and the key that groups it.
type Finding struct {
	Span    int
	Type    string
	Message string
	Key     string
}

// FindPerformance returns the performance issues in spans: a screen load with a frozen frame, a cold start of 5 s or
// more, and 5 or more HTTP calls with the same description under one parent span. Findings come in span order.
func FindPerformance(spans []*Span) []Finding {
	var out []Finding
	type call struct{ trace, parent, description string }
	calls := map[call][]int{}
	for i, s := range spans {
		switch s.Op {
		case "ui.load":
			if n, _ := s.Data[FramesFrozen].(float64); n > 0 {
				out = append(out, Finding{i, PerfFrozenFrames, fmt.Sprintf("%s froze %d times while it was shown", s.Description, int(n)), s.Description})
			}
		case "app.start.cold":
			if ms := *s.DurationMs; ms >= slowStartMs {
				out = append(out, Finding{i, PerfSlowStart, fmt.Sprintf("The app took %.1f s to show its first screen", float64(ms)/1000), "app start"})
			}
		case "http.client":
			k := call{s.TraceID, s.ParentSpanID, s.Description}
			calls[k] = append(calls[k], i)
		}
	}
	for k, at := range calls {
		if len(at) >= repeatedCallMin {
			out = append(out, Finding{at[0], PerfRepeatedHTTP, fmt.Sprintf("%s was called %d times in a row", k.description, len(at)), k.description})
		}
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Span < out[b].Span })
	return out
}

// PerformanceError is a finding as an error record for the inbox: handled, with the performance mechanism, a
// fingerprint that names it, and the span's trace.
func PerformanceError(f Finding, s *Span) *Error {
	handled := true
	return &Error{
		Exceptions:  []Exception{{Type: f.Type, Message: f.Message, Language: "native", Frames: []Frame{}}},
		Handled:     &handled,
		Mechanism:   MechanismPerformance,
		Fingerprint: []string{"performance", f.Type, f.Key},
		Trace:       &TraceRef{TraceID: s.TraceID, SpanID: s.SpanID},
	}
}
