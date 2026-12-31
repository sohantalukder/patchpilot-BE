// Package nativelines is the line table format of monitor-v1's native_lines
// symbol files (ADR-0036 §19): the functions and source lines of one ELF file,
// by address. The CLI builds it from an unstripped .so or Flutter's
// --split-debug-info file on the customer's machine; the worker reads it.
package nativelines

import (
	"bufio"
	"bytes"
	"cmp"
	"compress/gzip"
	"debug/dwarf"
	"debug/elf"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

// header starts every table, followed by a space and the build ID.
const header = "native-lines 1"

// Limits on a table the worker reads.
const (
	MaxBytes     = 256 << 20
	maxFunctions = 4 << 20
	maxRows      = 64 << 20
)

// Function is a function's address range [Start, End) and name.
type Function struct {
	Start, End uint64
	Name       string
}

// Row says the code at Address and after it, up to the next row, comes from File's Line.
type Row struct {
	Address uint64
	File    int
	Line    int
}

// Table is one ELF file's functions and line rows, each sorted by address.
type Table struct {
	BuildID   string
	Functions []Function
	Files     []string
	Rows      []Row
}

// FromELF reads the build ID, the functions (DWARF subprograms, else the
// symbol table) and the DWARF line rows of an ELF file. A file without a GNU
// build ID can't be matched to a crash and is refused, as is one with neither
// functions nor lines (a stripped file).
func FromELF(r io.ReaderAt) (Table, error) {
	f, err := elf.NewFile(r)
	if err != nil {
		return Table{}, errors.New("not an ELF file")
	}
	defer f.Close()
	var t Table
	if t.BuildID, err = buildID(f); err != nil {
		return Table{}, err
	}
	files := map[string]int{}
	if d, err := f.DWARF(); err == nil {
		if err := t.readDWARF(d, files); err != nil {
			return Table{}, fmt.Errorf("DWARF: %w", err)
		}
	}
	if len(t.Functions) == 0 {
		syms, _ := f.Symbols()
		for _, s := range syms {
			if elf.ST_TYPE(s.Info) == elf.STT_FUNC && s.Value != 0 && s.Name != "" {
				t.Functions = append(t.Functions, Function{Start: s.Value, End: s.Value + max(s.Size, 1), Name: s.Name})
			}
		}
	}
	if len(t.Functions) == 0 && len(t.Rows) == 0 {
		return Table{}, errors.New("no symbols or line information: upload the unstripped file")
	}
	t.sort()
	return t, nil
}

func buildID(f *elf.File) (string, error) {
	for _, s := range f.Sections {
		if s.Type != elf.SHT_NOTE {
			continue
		}
		b, err := s.Data()
		if err != nil {
			continue
		}
		for len(b) >= 12 {
			order := f.ByteOrder
			nameLen, descLen, typ := order.Uint32(b), order.Uint32(b[4:]), order.Uint32(b[8:])
			nameEnd := 12 + align4(uint64(nameLen))
			descEnd := nameEnd + align4(uint64(descLen))
			if descEnd > uint64(len(b)) {
				break
			}
			if typ == 3 && strings.TrimRight(string(b[12:12+nameLen]), "\x00") == "GNU" && descLen > 0 {
				return hex.EncodeToString(b[nameEnd : nameEnd+uint64(descLen)]), nil
			}
			b = b[descEnd:]
		}
	}
	return "", errors.New("no GNU build ID note: link with --build-id")
}

func align4(n uint64) uint64 { return (n + 3) &^ 3 }

func (t *Table) readDWARF(d *dwarf.Data, files map[string]int) error {
	r := d.Reader()
	for {
		e, err := r.Next()
		if err != nil {
			return err
		}
		if e == nil {
			return nil
		}
		switch e.Tag {
		case dwarf.TagCompileUnit:
			lr, err := d.LineReader(e)
			if err != nil {
				return err
			}
			if lr != nil {
				t.readLines(lr, files)
			}
		case dwarf.TagSubprogram:
			name, _ := e.Val(dwarf.AttrName).(string)
			if name == "" {
				name, _ = e.Val(dwarf.AttrLinkageName).(string)
			}
			if ranges, err := d.Ranges(e); err == nil && name != "" {
				for _, rg := range ranges {
					if rg[1] > rg[0] {
						t.Functions = append(t.Functions, Function{Start: rg[0], End: rg[1], Name: name})
					}
				}
			}
			continue
		}
		if e.Tag != dwarf.TagCompileUnit && e.Children {
			r.SkipChildren()
		}
	}
}

func (t *Table) readLines(lr *dwarf.LineReader, files map[string]int) {
	var e dwarf.LineEntry
	for lr.Next(&e) == nil {
		if e.EndSequence || e.File == nil || e.Line <= 0 {
			continue
		}
		i, ok := files[e.File.Name]
		if !ok {
			i = len(t.Files)
			files[e.File.Name] = i
			t.Files = append(t.Files, e.File.Name)
		}
		t.Rows = append(t.Rows, Row{Address: e.Address, File: i, Line: e.Line})
	}
}

func (t *Table) sort() {
	slices.SortStableFunc(t.Functions, func(a, b Function) int { return cmp.Compare(a.Start, b.Start) })
	slices.SortStableFunc(t.Rows, func(a, b Row) int { return cmp.Compare(a.Address, b.Address) })
}

// Encode writes the table as gzip of the text form in monitor-v1 "Symbol files".
func (t Table) Encode() ([]byte, error) {
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	w := bufio.NewWriter(z)
	fmt.Fprintf(w, "%s %s\n", header, t.BuildID)
	for _, f := range t.Functions {
		fmt.Fprintf(w, "F\t%x\t%x\t%s\n", f.Start, f.End, clean(f.Name))
	}
	written := 0
	for _, r := range t.Rows {
		for ; written <= r.File; written++ {
			fmt.Fprintf(w, "S\t%s\n", clean(t.Files[written]))
		}
		fmt.Fprintf(w, "L\t%x\t%d\t%d\n", r.Address, r.File, r.Line)
	}
	if err := errors.Join(w.Flush(), z.Close()); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func clean(s string) string { return strings.NewReplacer("\t", " ", "\n", " ", "\r", " ").Replace(s) }

// Decode reads an encoded table, refusing anything malformed, out of order
// or past the limits, and anything over MaxBytes once decompressed.
func Decode(b []byte) (Table, error) {
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return Table{}, errors.New("not a gzip file")
	}
	s := bufio.NewScanner(io.LimitReader(z, MaxBytes+1))
	s.Buffer(make([]byte, 64<<10), 64<<10)
	var t Table
	n, read := 0, 0
	bad := func(why string) (Table, error) { return Table{}, fmt.Errorf("line %d: %s", n, why) }
	for s.Scan() {
		n++
		line := s.Text()
		read += len(line) + 1
		if read > MaxBytes {
			return Table{}, fmt.Errorf("over %d MiB", MaxBytes>>20)
		}
		if n == 1 {
			id, ok := strings.CutPrefix(line, header+" ")
			if !ok || len(id) < 8 || len(id) > 64 || strings.Trim(id, "0123456789abcdef") != "" {
				return Table{}, errors.New("not a native-lines 1 table")
			}
			t.BuildID = id
			continue
		}
		p := strings.Split(line, "\t")
		switch {
		case p[0] == "F" && len(p) == 4 && len(t.Rows) == 0 && len(t.Files) == 0:
			start, err1 := strconv.ParseUint(p[1], 16, 64)
			end, err2 := strconv.ParseUint(p[2], 16, 64)
			if err1 != nil || err2 != nil || end <= start || len(t.Functions) == maxFunctions ||
				(len(t.Functions) > 0 && start < t.Functions[len(t.Functions)-1].Start) {
				return bad("a bad function")
			}
			t.Functions = append(t.Functions, Function{Start: start, End: end, Name: p[3]})
		case p[0] == "S" && len(p) == 2:
			t.Files = append(t.Files, p[1])
		case p[0] == "L" && len(p) == 4:
			addr, err1 := strconv.ParseUint(p[1], 16, 64)
			file, err2 := strconv.Atoi(p[2])
			ln, err3 := strconv.Atoi(p[3])
			if err1 != nil || err2 != nil || err3 != nil || file < 0 || file >= len(t.Files) || ln < 1 || len(t.Rows) == maxRows ||
				(len(t.Rows) > 0 && addr < t.Rows[len(t.Rows)-1].Address) {
				return bad("a bad line row")
			}
			t.Rows = append(t.Rows, Row{Address: addr, File: file, Line: ln})
		default:
			return bad("unknown")
		}
	}
	if err := s.Err(); err != nil {
		return Table{}, fmt.Errorf("line %d: %w", n+1, err)
	}
	if n == 0 {
		return Table{}, errors.New("empty")
	}
	return t, nil
}

// Lookup is the function, file and line of the code at addr. A row counts
// only inside the function that holds addr, or when no function does.
func (t Table) Lookup(addr uint64) (function, file string, line int, ok bool) {
	var fn *Function
	if i, _ := slices.BinarySearchFunc(t.Functions, addr+1, func(f Function, a uint64) int { return cmp.Compare(f.Start, a) }); i > 0 {
		if f := &t.Functions[i-1]; addr < f.End {
			fn = f
		}
	}
	if i, _ := slices.BinarySearchFunc(t.Rows, addr+1, func(r Row, a uint64) int { return cmp.Compare(r.Address, a) }); i > 0 {
		r := t.Rows[i-1]
		if fn == nil || r.Address >= fn.Start {
			file, line = t.Files[r.File], r.Line
		}
	}
	if fn != nil {
		function = fn.Name
	}
	return function, file, line, fn != nil || file != ""
}
