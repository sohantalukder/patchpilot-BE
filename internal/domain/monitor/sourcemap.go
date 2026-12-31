package monitor

import (
	"bytes"
	"compress/gzip"
	"encoding/gob"
	"encoding/json/v2"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Source map limits, checked while parsing so a hostile map can't take the
// worker's memory (ADR-0036 §19, threat "a malicious symbol file").
const (
	MaxSourceMapBytes = 64 << 20
	maxMapSources     = 100_000
	maxMapNames       = 1_000_000
	maxMapSegments    = 5_000_000
	maxKeptContent    = 32 << 20
)

// ErrSourceMap means a source map was refused; the message says why in plain words.
var ErrSourceMap = errors.New("source map")

func mapErr(format string, a ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrSourceMap}, a...)...)
}

// SourceLookup is a source map reduced to what symbolication needs: for each
// generated line its segments sorted by column, the source and name tables,
// and the text of the app's own sources (not node_modules) for excerpts. It
// is built once at upload, so each frame costs one binary search.
type SourceLookup struct {
	Sources []string
	Names   []string
	// Lines[i] are the segments of generated line i (0-based).
	Lines [][]Segment
	// Content holds the lines of the sources that shipped their text, by source index.
	Content map[int32][]string
}

// Segment maps a generated column to a source position; Name is -1 without a name.
type Segment struct {
	Col, Source, Line, SrcCol, Name int32
}

// Mapped is where a generated position came from, 1-based.
type Mapped struct {
	Source, Name string
	Line, Column int
	Context      *SourceContext
}

// SourceContext is the source lines around a frame (ADR-0036 §24: shown to monitoring.sensitive only).
type SourceContext struct {
	Pre  []string `json:"pre,omitzero"`
	Line string   `json:"line"`
	Post []string `json:"post,omitzero"`
}

const base64Digits = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"

var base64Value = func() (t [256]int8) {
	for i := range t {
		t[i] = -1
	}
	for i, c := range base64Digits {
		t[c] = int8(i)
	}
	return t
}()

// vlq decodes one base64 VLQ value from s at i and returns it and the next index.
func vlq(s string, i int) (int32, int, error) {
	var v int64
	shift := 0
	for {
		if i >= len(s) {
			return 0, i, mapErr("mappings end inside a value")
		}
		d := base64Value[s[i]]
		if d < 0 {
			return 0, i, mapErr("mappings hold a character that isn't base64")
		}
		i++
		v |= int64(d&31) << shift
		if d&32 == 0 {
			break
		}
		if shift += 5; shift > 30 {
			return 0, i, mapErr("a mappings value is too large")
		}
	}
	neg := v&1 == 1
	v >>= 1
	if neg {
		v = -v
	}
	return int32(v), i, nil
}

// ParseSourceMap reads a version 3 source map into a lookup. Index maps
// (sections) are refused; Metro, hermesc and the composed Hermes map aren't index maps.
func ParseSourceMap(data []byte) (*SourceLookup, error) {
	if len(data) > MaxSourceMapBytes {
		return nil, mapErr("the map is over %d MiB", MaxSourceMapBytes>>20)
	}
	var m struct {
		Version        int       `json:"version"`
		Sources        []string  `json:"sources"`
		Names          []string  `json:"names"`
		Mappings       string    `json:"mappings"`
		SourcesContent []*string `json:"sourcesContent"`
		SourceRoot     string    `json:"sourceRoot"`
		Sections       []any     `json:"sections"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, mapErr("the map isn't JSON a source map can be read from")
	}
	switch {
	case m.Sections != nil:
		return nil, mapErr("index maps with sections aren't supported; upload the composed map")
	case m.Version != 3:
		return nil, mapErr("only version 3 source maps are supported")
	case len(m.Sources) > maxMapSources || len(m.Names) > maxMapNames:
		return nil, mapErr("the map lists too many sources or names")
	}
	l := &SourceLookup{Sources: make([]string, len(m.Sources)), Names: m.Names, Content: map[int32][]string{}}
	for i, s := range m.Sources {
		if m.SourceRoot != "" && !strings.Contains(s, "://") && !strings.HasPrefix(s, "/") {
			s = strings.TrimSuffix(m.SourceRoot, "/") + "/" + s
		}
		l.Sources[i] = s
	}
	relativeSources(l.Sources)
	kept := 0
	for i, c := range m.SourcesContent {
		if i >= len(l.Sources) || c == nil || strings.Contains(l.Sources[i], "node_modules") || kept+len(*c) > maxKeptContent {
			continue
		}
		kept += len(*c)
		l.Content[int32(i)] = strings.Split(*c, "\n")
	}
	var src, srcLine, srcCol, name int32
	line, segments := []Segment{}, 0
	s := m.Mappings
	for i := 0; i <= len(s); {
		if i == len(s) || s[i] == ';' {
			sort.SliceStable(line, func(a, b int) bool { return line[a].Col < line[b].Col })
			l.Lines = append(l.Lines, line)
			line = nil
			i++
			if i > len(s) {
				break
			}
			continue
		}
		if s[i] == ',' {
			i++
			continue
		}
		var fields [5]int32
		n := 0
		for n < 5 && i < len(s) && s[i] != ',' && s[i] != ';' {
			v, next, err := vlq(s, i)
			if err != nil {
				return nil, err
			}
			fields[n], i, n = v, next, n+1
		}
		if n != 1 && n != 4 && n != 5 {
			return nil, mapErr("a mappings segment has %d fields", n)
		}
		col := fields[0]
		if len(line) > 0 {
			col += line[len(line)-1].Col
		}
		if n == 1 {
			line = append(line, Segment{Col: col, Source: -1, Name: -1})
		} else {
			src, srcLine, srcCol = src+fields[1], srcLine+fields[2], srcCol+fields[3]
			seg := Segment{Col: col, Source: src, Line: srcLine, SrcCol: srcCol, Name: -1}
			if n == 5 {
				name += fields[4]
				seg.Name = name
			}
			if src < 0 || int(src) >= len(l.Sources) || srcLine < 0 || srcCol < 0 || (n == 5 && (name < 0 || int(name) >= len(l.Names))) {
				return nil, mapErr("a mappings segment points outside the map's sources or names")
			}
			line = append(line, seg)
		}
		if col < 0 {
			return nil, mapErr("a mappings segment has a negative column")
		}
		if segments++; segments > maxMapSegments {
			return nil, mapErr("the map has more than %d segments", maxMapSegments)
		}
	}
	return l, nil
}

// Find maps a 1-based generated line and column to its source, with up to
// three lines of context either side when the source's text shipped.
func (l *SourceLookup) Find(line, column int) (Mapped, bool) {
	if line < 1 || line > len(l.Lines) || column < 1 {
		return Mapped{}, false
	}
	segs := l.Lines[line-1]
	col := int32(column - 1)
	i := sort.Search(len(segs), func(i int) bool { return segs[i].Col > col }) - 1
	if i < 0 || segs[i].Source < 0 {
		return Mapped{}, false
	}
	g := segs[i]
	out := Mapped{Source: l.Sources[g.Source], Line: int(g.Line) + 1, Column: int(g.SrcCol) + 1}
	if g.Name >= 0 {
		out.Name = l.Names[g.Name]
	}
	if text, ok := l.Content[g.Source]; ok && int(g.Line) < len(text) {
		lo, hi := max(0, int(g.Line)-3), min(len(text), int(g.Line)+4)
		out.Context = &SourceContext{Pre: cut(text[lo:g.Line]), Line: cutLine(text[g.Line]), Post: cut(text[g.Line+1 : hi])}
	}
	return out, true
}

func cutLine(s string) string {
	if len(s) > 240 {
		return truncateUTF8(s, 240)
	}
	return s
}

func cut(lines []string) []string {
	out := make([]string, len(lines))
	for i, s := range lines {
		out[i] = cutLine(s)
	}
	return out
}

func truncateUTF8(s string, n int) string {
	for n > 0 && n < len(s) && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}

// Encode is the lookup as stored in the monitoring bucket: gob, gzipped.
func (l *SourceLookup) Encode() ([]byte, error) {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	if err := gob.NewEncoder(z).Encode(l); err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// DecodeLookup reads a lookup Encode wrote.
func DecodeLookup(data []byte) (*SourceLookup, error) {
	z, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	var l SourceLookup
	if err := gob.NewDecoder(z).Decode(&l); err != nil {
		return nil, err
	}
	return &l, nil
}

// relativeSources drops the build machine's paths, which name its user and
// folders: a library file keeps the path from node_modules/ on, an app file
// the path below the app files' common directory.
func relativeSources(sources []string) {
	root := ""
	for _, s := range sources {
		if !strings.HasPrefix(s, "/") || strings.Contains(s, "/node_modules/") {
			continue
		}
		dir := s[:strings.LastIndex(s, "/")+1]
		if root == "" {
			root = dir
		}
		for !strings.HasPrefix(dir, root) {
			root = root[:strings.LastIndex(strings.TrimSuffix(root, "/"), "/")+1]
		}
	}
	for i, s := range sources {
		switch {
		case strings.Contains(s, "/node_modules/"):
			sources[i] = s[strings.LastIndex(s, "/node_modules/")+1:]
		case root != "" && root != "/" && strings.HasPrefix(s, root):
			sources[i] = s[len(root):]
		}
	}
}
