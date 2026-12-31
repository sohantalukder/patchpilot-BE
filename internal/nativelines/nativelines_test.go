package nativelines

import (
	"bytes"
	"compress/gzip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// linuxELF builds a small Go program for linux/arm64 with a GNU build ID,
// which gives a real ELF file with DWARF line tables.
func linuxELF(t *testing.T) []byte {
	t.Helper()
	dir := t.TempDir()
	src := "package main\n\nfunc main() {\n\tprintln(\"hi\")\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module demo\n\ngo 1.22\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "build", "-ldflags=-B=0xdeadbeefcafe0001", "-o", "demo", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH=arm64", "CGO_ENABLED=0", "GOFLAGS=")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	b, err := os.ReadFile(filepath.Join(dir, "demo"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestFromELFEncodeDecodeLookup(t *testing.T) {
	tab, err := FromELF(bytes.NewReader(linuxELF(t)))
	if err != nil {
		t.Fatal(err)
	}
	if tab.BuildID != "deadbeefcafe0001" {
		t.Fatalf("build ID %q", tab.BuildID)
	}
	var main Function
	for _, f := range tab.Functions {
		if f.Name == "main.main" {
			main = f
		}
	}
	if main.Start == 0 {
		t.Fatal("main.main not among the functions")
	}
	enc, err := tab.Encode()
	if err != nil {
		t.Fatal(err)
	}
	got, err := Decode(enc)
	if err != nil {
		t.Fatal(err)
	}
	fn, file, line, ok := got.Lookup(main.Start + 4)
	if !ok || fn != "main.main" || !strings.HasSuffix(file, "main.go") || line < 3 || line > 5 {
		t.Fatalf("lookup = %q %q %d %v", fn, file, line, ok)
	}
	if _, _, _, ok := got.Lookup(0); ok {
		t.Fatal("address 0 resolved")
	}
}

func gz(s string) []byte {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	z.Write([]byte(s))
	z.Close()
	return b.Bytes()
}

func TestDecodeRefusesMalformedTables(t *testing.T) {
	for name, text := range map[string]string{
		"no header":         "F\t10\t20\tf\n",
		"bad build ID":      "native-lines 1 XYZ\n",
		"row before file":   "native-lines 1 abcdef12\nL\t10\t0\t1\n",
		"rows out of order": "native-lines 1 abcdef12\nS\ta.c\nL\t20\t0\t1\nL\t10\t0\t2\n",
		"empty function":    "native-lines 1 abcdef12\nF\t10\t10\tf\n",
		"function late":     "native-lines 1 abcdef12\nS\ta.c\nF\t10\t20\tf\n",
		"unknown line":      "native-lines 1 abcdef12\nX\n",
	} {
		if _, err := Decode(gz(text)); err == nil {
			t.Errorf("%s: decoded", name)
		}
	}
	if _, err := Decode([]byte("plain")); err == nil {
		t.Error("plain text decoded")
	}
}

func FuzzDecode(f *testing.F) {
	f.Add(gz("native-lines 1 abcdef12\nF\t10\t20\tf\nS\ta.c\nL\t10\t0\t3\n"), uint64(12))
	f.Fuzz(func(t *testing.T, b []byte, addr uint64) {
		if tab, err := Decode(b); err == nil {
			tab.Lookup(addr)
		}
	})
}
