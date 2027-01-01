package nativelines

import (
	"cmp"
	"debug/macho"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"slices"
)

// lcUUID is the Mach-O load command that holds a binary's UUID.
const lcUUID = 0x1b

// FromMachO reads each architecture of a thin or universal Mach-O file (a dSYM's DWARF file or an unstripped binary)
// into a table keyed by its UUID, in 32 lowercase hexadecimal digits (ADR-0054 §3). Addresses are made relative to
// the __TEXT segment, so an image base plus a frame's offset into the binary looks up.
func FromMachO(r io.ReaderAt) ([]Table, error) {
	var files []*macho.File
	if fat, err := macho.NewFatFile(r); err == nil {
		defer fat.Close()
		for _, a := range fat.Arches {
			files = append(files, a.File)
		}
	} else if f, err := macho.NewFile(r); err == nil {
		defer f.Close()
		files = append(files, f)
	} else {
		return nil, errors.New("not a Mach-O file")
	}
	var out []Table
	for _, f := range files {
		t, err := fromMachOFile(f)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

func fromMachOFile(f *macho.File) (Table, error) {
	var t Table
	for _, l := range f.Loads {
		raw := l.Raw()
		if len(raw) >= 24 && f.ByteOrder.Uint32(raw) == lcUUID {
			t.BuildID = hex.EncodeToString(raw[8:24])
		}
	}
	if t.BuildID == "" {
		return Table{}, errors.New("no LC_UUID: the file can't be matched to a crash")
	}
	var text uint64
	if s := f.Segment("__TEXT"); s != nil {
		text = s.Addr
	}
	files := map[string]int{}
	if d, err := f.DWARF(); err == nil {
		if err := t.readDWARF(d, files); err != nil {
			return Table{}, fmt.Errorf("DWARF: %w", err)
		}
	}
	if len(t.Functions) == 0 && f.Symtab != nil {
		var syms []macho.Symbol
		for _, s := range f.Symtab.Syms {
			if s.Sect != 0 && s.Type&0x0e == 0x0e && s.Value >= text && s.Name != "" {
				syms = append(syms, s)
			}
		}
		slices.SortFunc(syms, func(a, b macho.Symbol) int { return cmp.Compare(a.Value, b.Value) })
		for i, s := range syms {
			end := s.Value + 1
			if i+1 < len(syms) && syms[i+1].Value > s.Value {
				end = syms[i+1].Value
			}
			t.Functions = append(t.Functions, Function{Start: s.Value, End: end, Name: s.Name})
		}
	}
	if len(t.Functions) == 0 && len(t.Rows) == 0 {
		return Table{}, fmt.Errorf("%s: no symbols or line information: upload the dSYM", t.BuildID)
	}
	for i := range t.Functions {
		t.Functions[i].Start -= min(t.Functions[i].Start, text)
		t.Functions[i].End -= min(t.Functions[i].End, text)
	}
	for i := range t.Rows {
		t.Rows[i].Address -= min(t.Rows[i].Address, text)
	}
	t.sort()
	return t, nil
}
