package monitor

import (
	"errors"
	"os"
	"strings"
	"testing"
)

// vlqEncode writes one value the way source maps do, for building test maps.
func vlqEncode(v int32) string {
	u := uint32(v) << 1
	if v < 0 {
		u = uint32(-v)<<1 | 1
	}
	var b strings.Builder
	for {
		d := u & 31
		if u >>= 5; u > 0 {
			d |= 32
		}
		b.WriteByte(base64Digits[d])
		if u == 0 {
			return b.String()
		}
	}
}

// mappings encodes lines of segments {col, src, line, srcCol, name(-1 for none)} with relative values.
func mappings(lines [][][5]int32) string {
	var out []string
	var src, line, col, name int32
	for _, segs := range lines {
		var parts []string
		var gen int32
		for _, s := range segs {
			p := vlqEncode(s[0]-gen) + vlqEncode(s[1]-src) + vlqEncode(s[2]-line) + vlqEncode(s[3]-col)
			gen, src, line, col = s[0], s[1], s[2], s[3]
			if s[4] >= 0 {
				p += vlqEncode(s[4] - name)
				name = s[4]
			}
			parts = append(parts, p)
		}
		out = append(out, strings.Join(parts, ","))
	}
	return strings.Join(out, ";")
}

func TestSourceMapFindsSourcesNamesAndContext(t *testing.T) {
	m := mappings([][][5]int32{
		{{0, 0, 0, 0, -1}, {100, 0, 9, 4, 0}, {582214, 1, 2, 2, 1}},
		{{5, 1, 0, 0, -1}},
	})
	data := `{"version":3,"sources":["src/App.tsx","node_modules/react/index.js"],"names":["crash","render"],"mappings":"` + m +
		`","sourcesContent":["l1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\nl9\nthrow new RangeError()\nl11\nl12","secret library text"]}`
	l, err := ParseSourceMap([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	got, ok := l.Find(1, 150)
	if !ok || got.Source != "src/App.tsx" || got.Name != "crash" || got.Line != 10 || got.Column != 5 {
		t.Fatalf("Find(1, 150) = %+v %v", got, ok)
	}
	if c := got.Context; c == nil || c.Line != "throw new RangeError()" || len(c.Pre) != 3 || c.Pre[2] != "l9" || len(c.Post) != 2 {
		t.Fatalf("context = %+v", got.Context)
	}
	if got, ok := l.Find(1, 582215); !ok || got.Source != "node_modules/react/index.js" || got.Name != "render" || got.Context != nil {
		t.Fatalf("a library frame = %+v %v (its text must not be kept)", got, ok)
	}
	if _, ok := l.Find(3, 1); ok {
		t.Fatal("a line past the map was found")
	}
	enc, err := l.Encode()
	if err != nil {
		t.Fatal(err)
	}
	back, err := DecodeLookup(enc)
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := back.Find(1, 150); again.Name != "crash" || again.Context == nil {
		t.Fatalf("after encoding: %+v", again)
	}
}

func TestSourceMapRefusals(t *testing.T) {
	for name, data := range map[string]string{
		"not json":     `{"version":3,`,
		"version 2":    `{"version":2,"sources":[],"names":[],"mappings":""}`,
		"index map":    `{"version":3,"sections":[]}`,
		"bad char":     `{"version":3,"sources":["a"],"names":[],"mappings":"A!AA"}`,
		"two fields":   `{"version":3,"sources":["a"],"names":[],"mappings":"AA"}`,
		"out of range": `{"version":3,"sources":["a"],"names":[],"mappings":"ACAA"}`,
		"bad name":     `{"version":3,"sources":["a"],"names":[],"mappings":"AAAAA"}`,
		"unterminated": `{"version":3,"sources":["a"],"names":[],"mappings":"g"}`,
	} {
		if _, err := ParseSourceMap([]byte(data)); !errors.Is(err, ErrSourceMap) {
			t.Errorf("%s: err = %v, want ErrSourceMap", name, err)
		}
	}
	if _, err := ParseSourceMap(make([]byte, MaxSourceMapBytes+1)); !errors.Is(err, ErrSourceMap) {
		t.Errorf("an oversize map: err = %v", err)
	}
}

// TestRealMetroMap parses a map from a real React Native build when one is
// given in PP_SOURCE_MAP (examples/bare-rn writes one with assembleRelease).
func TestRealMetroMap(t *testing.T) {
	p := os.Getenv("PP_SOURCE_MAP")
	if p == "" {
		t.Skip("PP_SOURCE_MAP not set")
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	l, err := ParseSourceMap(data)
	if err != nil {
		t.Fatal(err)
	}
	segs := 0
	for _, line := range l.Lines {
		segs += len(line)
	}
	t.Logf("%d sources, %d names, %d lines, %d segments, %d sources with text", len(l.Sources), len(l.Names), len(l.Lines), segs, len(l.Content))
}

func FuzzParseSourceMap(f *testing.F) {
	f.Add([]byte(`{"version":3,"sources":["a.js"],"names":["f"],"mappings":"AAAAA,KAAK;AACA","sourcesContent":["x\ny"]}`))
	f.Add([]byte(`{"version":3,"sources":[],"names":[],"mappings":";;;"}`))
	f.Add([]byte(`{"version":3,"sources":["a"],"names":[],"mappings":"gggggggggggggggggggg"}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		l, err := ParseSourceMap(data)
		if err != nil {
			return
		}
		for line := 1; line <= len(l.Lines) && line < 4; line++ {
			for _, col := range []int{1, 2, 1000, 1 << 30} {
				l.Find(line, col)
			}
		}
	})
}

func TestSourcePathsDropTheBuildMachine(t *testing.T) {
	s := []string{"/Users/jane/work/shop/App.tsx", "/Users/jane/work/shop/src/cart.ts", "/Users/jane/work/shop/node_modules/react/index.js", "webpack://x/y.js"}
	relativeSources(s)
	want := []string{"App.tsx", "src/cart.ts", "node_modules/react/index.js", "webpack://x/y.js"}
	for i := range s {
		if s[i] != want[i] {
			t.Fatalf("relativeSources = %q, want %q", s, want)
		}
	}
}
