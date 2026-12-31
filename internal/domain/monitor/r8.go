package monitor

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/gob"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// R8Map is a parsed R8 mapping.txt (monitor-v1 "Symbol files"), read the
// way rust-proguard reads it: classes by obfuscated name, and their members
// by obfuscated method name in file order, which keeps inline chains together.
type R8Map struct {
	Classes map[string]*R8Class
	// Files is the source file R8 recorded for an original class name.
	Files map[string]string
}

// R8Class is one class: its original name and members.
type R8Class struct {
	Name    string
	Methods map[string][]R8Member
}

// R8Member is one method line of the mapping. ObfStart and ObfEnd are the
// obfuscated line range (0 when the line has none); Class is set when the
// method came from another class by inlining.
type R8Member struct {
	ObfStart, ObfEnd   int
	Class, Method      string
	OrigStart, OrigEnd int
	Synthesized        bool
}

// maxR8Lines bounds what one mapping may hold.
const maxR8Lines = 8 << 20

// ParseR8 reads an R8 or ProGuard mapping. Field lines and metadata other
// than source files and synthesized members are skipped.
func ParseR8(b []byte) (*R8Map, error) {
	m := &R8Map{Classes: map[string]*R8Class{}, Files: map[string]string{}}
	s := bufio.NewScanner(bytes.NewReader(b))
	s.Buffer(make([]byte, 64<<10), 1<<20)
	var cur *R8Class
	var last *R8Member
	lastObf := ""
	n := 0
	for s.Scan() {
		if n++; n > maxR8Lines {
			return nil, fmt.Errorf("R8 mapping: over %d lines", maxR8Lines)
		}
		line := s.Text()
		trim := strings.TrimSpace(line)
		switch {
		case trim == "":
		case strings.HasPrefix(trim, "#"):
			var meta struct {
				ID       string `json:"id"`
				FileName string `json:"fileName"`
			}
			if json.Unmarshal([]byte(strings.TrimSpace(trim[1:])), &meta) != nil {
				continue
			}
			switch {
			case meta.ID == "sourceFile" && cur != nil && last == nil && meta.FileName != "":
				m.Files[cur.Name] = meta.FileName
			case meta.ID == "com.android.tools.r8.synthesized" && last != nil:
				last.Synthesized = true
				cur.Methods[lastObf][len(cur.Methods[lastObf])-1] = *last
			}
		case line[0] != ' ' && line[0] != '\t':
			orig, obf, ok := strings.Cut(trim, " -> ")
			if !ok || !strings.HasSuffix(obf, ":") {
				return nil, fmt.Errorf("R8 mapping: line %d is not a class line", n)
			}
			cur, last = &R8Class{Name: orig, Methods: map[string][]R8Member{}}, nil
			m.Classes[strings.TrimSuffix(obf, ":")] = cur
		default:
			if cur == nil {
				return nil, fmt.Errorf("R8 mapping: line %d is a member before any class", n)
			}
			mem, obf, ok := parseR8Member(trim)
			if !ok {
				last = nil
				continue
			}
			cur.Methods[obf] = append(cur.Methods[obf], mem)
			last, lastObf = &cur.Methods[obf][len(cur.Methods[obf])-1], obf
		}
	}
	if err := s.Err(); err != nil {
		return nil, fmt.Errorf("R8 mapping: line %d: %w", n+1, err)
	}
	if len(m.Classes) == 0 {
		return nil, errors.New("R8 mapping: no classes")
	}
	return m, nil
}

// parseR8Member reads `[a:b:]type [class.]method(args)[:c[:d]] -> obf`;
// ok is false for a field.
func parseR8Member(s string) (m R8Member, obf string, ok bool) {
	left, obf, found := strings.Cut(s, " -> ")
	if !found || !strings.Contains(left, "(") {
		return R8Member{}, "", false
	}
	if a, rest, ok := cutInt(left); ok {
		if b, rest2, ok := cutInt(rest); ok {
			m.ObfStart, m.ObfEnd, left = a, b, rest2
		}
	}
	open, closing := strings.Index(left, "("), strings.LastIndex(left, ")")
	if closing < open {
		return R8Member{}, "", false
	}
	sig, tail := left[:open], left[closing+1:]
	if sp := strings.LastIndexByte(sig, ' '); sp >= 0 {
		sig = sig[sp+1:]
	}
	m.Method = sig
	if dot := strings.LastIndexByte(sig, '.'); dot >= 0 {
		m.Class, m.Method = sig[:dot], sig[dot+1:]
	}
	if tail, ok := strings.CutPrefix(tail, ":"); ok {
		c, d, _ := strings.Cut(tail, ":")
		m.OrigStart, _ = strconv.Atoi(c)
		m.OrigEnd, _ = strconv.Atoi(d)
	}
	return m, obf, m.Method != ""
}

func cutInt(s string) (int, string, bool) {
	num, rest, ok := strings.Cut(s, ":")
	n, err := strconv.Atoi(num)
	return n, rest, ok && err == nil
}

// R8Frame is one original frame Retrace gives.
type R8Frame struct {
	Class, Method, File string
	Line                int
}

// Retrace turns one obfuscated frame into the original frames, innermost
// first: several when R8 inlined methods into it. Nothing means the class or
// method isn't in the mapping.
func (m *R8Map) Retrace(class, method string, line int) []R8Frame {
	c := m.Classes[class]
	if c == nil {
		return nil
	}
	members := c.Methods[method]
	var chain []R8Member
	for i, mem := range members {
		if line > 0 && mem.ObfEnd > 0 && line >= mem.ObfStart && line <= mem.ObfEnd {
			chain = sameRange(members[i:])
			break
		}
	}
	if chain == nil {
		names := map[string]bool{}
		for _, mem := range members {
			if mem.ObfEnd == 0 || line == 0 {
				names[mem.Class+"."+mem.Method] = true
				chain = append(chain[:0], mem)
			}
		}
		if len(names) != 1 {
			return nil
		}
	}
	var out []R8Frame
	for i, mem := range chain {
		if mem.Synthesized {
			continue
		}
		f := R8Frame{Class: cmpOr(mem.Class, c.Name), Method: mem.Method, Line: mem.OrigStart}
		if i == 0 && mem.ObfEnd > 0 && mem.OrigEnd > 0 && mem.OrigEnd-mem.OrigStart == mem.ObfEnd-mem.ObfStart {
			f.Line = mem.OrigStart + line - mem.ObfStart
		}
		f.File = m.Files[f.Class]
		out = append(out, f)
	}
	return out
}

// sameRange is the inline chain at the start of members: every member with the first one's obfuscated range.
func sameRange(members []R8Member) []R8Member {
	n := 1
	for n < len(members) && members[n].ObfStart == members[0].ObfStart && members[n].ObfEnd == members[0].ObfEnd {
		n++
	}
	return members[:n]
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Encode writes the parsed mapping for the monitoring bucket.
func (m *R8Map) Encode() ([]byte, error) {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	if err := errors.Join(gob.NewEncoder(z).Encode(m), z.Close()); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// DecodeR8 reads a mapping Encode wrote.
func DecodeR8(data []byte) (*R8Map, error) {
	z, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	var m R8Map
	if err := gob.NewDecoder(z).Decode(&m); err != nil {
		return nil, err
	}
	return &m, nil
}
