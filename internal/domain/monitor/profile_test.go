package monitor

import "testing"

func TestSelfTimes(t *testing.T) {
	frames := []ProfileFrame{{Function: "a.Main.run", InApp: true}, {Function: "android.View.draw"}, {Function: "a.Cart.bind", InApp: true}}
	p := Profile{TraceID: "0123456789abcdef0123456789abcdef", Frames: frames, Samples: []ProfileSample{
		{T: 0, Stack: []int{1, 0}}, {T: 10, Stack: []int{1, 0}}, {T: 20, Stack: []int{2, 0}}, {T: 500, Stack: []int{2, 0}},
	}}
	if !p.check() || p.DurationMs() != 500 {
		t.Fatalf("check or duration: %d", p.DurationMs())
	}
	got, total := SelfTimes([]Profile{p, p}, 10)
	if total != 2*(10+10+100+10) || len(got) != 2 || got[0].Function != "a.Cart.bind" || got[0].SelfMs != 220 || !got[0].InApp || got[1].SelfMs != 40 {
		t.Fatalf("self times = %+v, total %d", got, total)
	}
	for _, bad := range []Profile{
		{TraceID: "x", Frames: frames, Samples: p.Samples},
		{TraceID: p.TraceID, Frames: frames, Samples: []ProfileSample{{T: 0, Stack: []int{5}}}},
		{TraceID: p.TraceID, Frames: frames, Samples: []ProfileSample{{T: 20, Stack: []int{0}}, {T: 10, Stack: []int{0}}}},
		{TraceID: p.TraceID, Frames: []ProfileFrame{{Function: ""}}, Samples: []ProfileSample{{T: 0, Stack: []int{0}}}},
	} {
		if bad.check() {
			t.Errorf("%+v passed", bad)
		}
	}
}
