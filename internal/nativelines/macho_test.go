package nativelines

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// darwinMachO builds a small Go program for darwin/arm64, which gives a real Mach-O file with an LC_UUID, a __TEXT
// segment at 0x100000000 and DWARF line tables.
func darwinMachO(t *testing.T) []byte {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {\n\tprintln(\"hi\")\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module demo\n\ngo 1.22\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "build", "-o", "demo", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOOS=darwin", "GOARCH=arm64", "CGO_ENABLED=0", "GOFLAGS=")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	b, err := os.ReadFile(filepath.Join(dir, "demo"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestFromMachOKeysByUUIDWithOffsetsFromText(t *testing.T) {
	tabs, err := FromMachO(bytes.NewReader(darwinMachO(t)))
	if err != nil {
		t.Fatal(err)
	}
	if len(tabs) != 1 || len(tabs[0].BuildID) != 32 {
		t.Fatalf("tables = %d, UUID %q", len(tabs), tabs[0].BuildID)
	}
	var main Function
	for _, f := range tabs[0].Functions {
		if f.Name == "main.main" {
			main = f
		}
	}
	if main.Start == 0 || main.Start >= 0x100000000 {
		t.Fatalf("main.main at %#x, want an offset from __TEXT", main.Start)
	}
	enc, err := tabs[0].Encode()
	if err != nil {
		t.Fatal(err)
	}
	got, err := Decode(enc)
	if err != nil {
		t.Fatal(err)
	}
	if fn, file, line, ok := got.Lookup(main.Start + 4); !ok || fn != "main.main" || !strings.HasSuffix(file, "main.go") || line < 3 || line > 5 {
		t.Fatalf("lookup = %q %q %d %v", fn, file, line, ok)
	}
	if _, err := FromMachO(bytes.NewReader(linuxELF(t))); err == nil {
		t.Fatal("an ELF file read as Mach-O")
	}
}
