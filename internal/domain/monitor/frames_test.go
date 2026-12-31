package monitor

import (
	"bytes"
	"testing"
)

func TestReencodeFrames(t *testing.T) {
	a, b := withComment(testJPEG(t, 20, 40), "GPS 51.5"), testJPEG(t, 30, 30)
	sizes := [][2]int{{20, 40}, {30, 30}}
	out, err := ReencodeFrames(JoinFrames([][]byte{a, b}), sizes)
	if err != nil {
		t.Fatal(err)
	}
	frames, err := SplitFrames(out)
	if err != nil || len(frames) != 2 || bytes.Contains(out, []byte("GPS")) {
		t.Fatalf("stored bundle: %d frames, %v; want 2 without metadata", len(frames), err)
	}
	for name, c := range map[string]struct {
		raw   []byte
		sizes [][2]int
	}{
		"fewer frames than declared": {JoinFrames([][]byte{a}), sizes},
		"a frame of another size":    {JoinFrames([][]byte{a, b}), [][2]int{{20, 40}, {31, 30}}},
		"a frame over 480":           {JoinFrames([][]byte{testJPEG(t, 481, 10)}), [][2]int{{481, 10}}},
		"a length past the end":      {append([]byte{0, 0, 9, 0}, a...), [][2]int{{20, 40}}},
		"a zero length":              {[]byte{0, 0, 0, 0}, [][2]int{{1, 1}}},
		"trailing bytes":             {append(JoinFrames([][]byte{a}), 1, 2), [][2]int{{20, 40}}},
		"not a JPEG inside":          {JoinFrames([][]byte{[]byte("<html>")}), [][2]int{{1, 1}}},
	} {
		if _, err := ReencodeFrames(c.raw, c.sizes); err == nil {
			t.Errorf("%s: accepted, want refused", name)
		}
	}
}
