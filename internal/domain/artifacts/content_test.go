package artifacts

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
)

func hermes(magic uint64, version uint32) []byte {
	b := make([]byte, 64)
	binary.LittleEndian.PutUint64(b, magic)
	binary.LittleEndian.PutUint32(b[8:], version)
	return b
}

func TestCheckAccepts(t *testing.T) {
	tests := []struct {
		name, mediaType string
		kind            Kind
		data            []byte
	}{
		{"hermes bundle", "application/vnd.hermes-bytecode", HermesBundle, hermes(hermesMagic, 96)},
		{"png", "image/png", Asset, []byte("\x89PNG\r\n\x1a\n rest")},
		{"jpeg", "image/jpeg", Asset, []byte("\xff\xd8\xff\xe0 rest")},
		{"gif", "image/gif", Asset, []byte("GIF89a rest")},
		{"webp", "image/webp", Asset, []byte("RIFF\x10\x00\x00\x00WEBPVP8 ")},
		{"ttf", "font/ttf", Asset, []byte("\x00\x01\x00\x00 rest")},
		{"otf", "font/otf", Asset, []byte("OTTO rest")},
		{"woff2", "font/woff2", Asset, []byte("wOF2 rest")},
		{"json", "text/plain; charset=utf-8", Asset, []byte(`{"title":"héllo ✓"}`)},
		{"svg", "text/plain; charset=utf-8", Asset, []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := Check(tt.kind, bytes.NewReader(tt.data))
			if err != nil || c.MediaType != tt.mediaType {
				t.Fatalf("Check = %+v, %v; want %s", c, err, tt.mediaType)
			}
		})
	}
	c, _ := Check(HermesBundle, bytes.NewReader(hermes(hermesMagic, 96)))
	if c.BytecodeVersion == nil || *c.BytecodeVersion != 96 {
		t.Fatalf("bytecode version = %v, want 96", c.BytecodeVersion)
	}
}

func TestCheckRejects(t *testing.T) {
	big := bytes.Repeat([]byte("a"), 200<<10)
	tests := []struct {
		name string
		kind Kind
		data []byte
	}{
		{"plain JS as bundle", HermesBundle, []byte("var a = 1;\nconsole.log(a);")},
		{"delta-prepped bytecode", HermesBundle, hermes(^hermesMagic, 96)},
		{"truncated bundle", HermesBundle, hermes(hermesMagic, 96)[:10]},
		{"png as bundle", HermesBundle, []byte("\x89PNG\r\n\x1a\n rest of it")},
		{"bytecode as asset", Asset, hermes(hermesMagic, 96)},
		{"zip (apk, ipa, jar)", Asset, []byte("PK\x03\x04 rest")},
		{"elf", Asset, []byte("\x7fELF\x02\x01\x01")},
		{"mach-o", Asset, []byte("\xcf\xfa\xed\xfe\x07\x00")},
		{"fat mach-o", Asset, []byte("\xca\xfe\xba\xbe\x00\x00")},
		{"pe", Asset, []byte("MZ\x90\x00\x03\x00\x00\x00")},
		{"dex", Asset, []byte("dex\n035\x00")},
		{"wasm", Asset, []byte("\x00asm\x01\x00\x00\x00")},
		{"script", Asset, []byte("#!/bin/sh\nrm -rf /\n")},
		{"invalid utf-8", Asset, []byte("abc\xff\xfe")},
		{"NUL deep in text", Asset, append(append([]byte{}, big...), 0)},
		{"riff that is not webp", Asset, []byte("RIFF\x10\x00\x00\x00WAVEfmt ")},
		{"unknown kind", Kind("apk"), []byte("x")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Check(tt.kind, bytes.NewReader(tt.data)); !errors.Is(err, ErrRejected) {
				t.Fatalf("Check err = %v, want ErrRejected", err)
			}
		})
	}
}

func FuzzCheck(f *testing.F) {
	f.Add([]byte("\x89PNG\r\n\x1a\n"), true)
	f.Add(hermes(hermesMagic, 96), false)
	f.Fuzz(func(t *testing.T, data []byte, asset bool) {
		kind := HermesBundle
		if asset {
			kind = Asset
		}
		c, err := Check(kind, bytes.NewReader(data))
		if err == nil && c.MediaType == "" {
			t.Fatal("accepted without a media type")
		}
		if err != nil && !errors.Is(err, ErrRejected) {
			t.Fatalf("unexpected error kind: %v", err)
		}
	})
}
