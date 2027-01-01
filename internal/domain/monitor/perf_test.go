package monitor

import "testing"

func TestFindPerformance(t *testing.T) {
	ms := func(n int64) *int64 { return &n }
	span := func(op, desc, parent string, dur int64, data map[string]any) *Span {
		return &Span{TraceID: "4bf92f3577b34da6a3ce929d0e0e4736", SpanID: "00f067aa0ba902b7", ParentSpanID: parent, Op: op, Description: desc, DurationMs: ms(dur), Data: data}
	}
	spans := []*Span{
		span("ui.load", "CheckoutPage", "", 900, map[string]any{FramesTotal: 100.0, FramesSlow: 4.0, FramesFrozen: 2.0}),
		span("ui.load", "Home", "", 300, map[string]any{FramesTotal: 50.0, FramesSlow: 0.0, FramesFrozen: 0.0}),
		span("app.start.cold", "Cold start", "a", 6_200, nil),
		span("app.start.cold", "Cold start", "a", 900, nil),
	}
	for range 5 {
		spans = append(spans, span("http.client", "GET /v1/price", "p1", 40, nil))
	}
	for range 4 {
		spans = append(spans, span("http.client", "GET /v1/cart", "p1", 40, nil))
	}
	spans = append(spans, span("http.client", "GET /v1/price", "p2", 40, nil))
	got := FindPerformance(spans)
	want := []Finding{
		{0, PerfFrozenFrames, "CheckoutPage froze 2 times while it was shown", "CheckoutPage"},
		{2, PerfSlowStart, "The app took 6.2 s to show its first screen", "app start"},
		{4, PerfRepeatedHTTP, "GET /v1/price was called 5 times in a row", "GET /v1/price"},
	}
	if len(got) != len(want) {
		t.Fatalf("findings = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("finding %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	e := PerformanceError(got[0], spans[0])
	if e.Mechanism != MechanismPerformance || !*e.Handled || e.Fingerprint[1] != PerfFrozenFrames || e.Trace.SpanID != "00f067aa0ba902b7" || mechanisms[MechanismPerformance] {
		t.Fatalf("error = %+v; an SDK must not be able to send the performance mechanism", e)
	}
}
