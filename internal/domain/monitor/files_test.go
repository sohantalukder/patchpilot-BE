package monitor

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestCleanFile(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{R: 255, A: 255})
	var p bytes.Buffer
	if err := png.Encode(&p, img); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, typ string
		raw       []byte
		ok        bool
	}{
		{"text", "text/plain", []byte("cart: 4 items\n"), true},
		{"text with NUL", "text/plain", []byte("a\x00b"), false},
		{"bad UTF-8", "text/plain", []byte{0xff, 0xfe}, false},
		{"json", "application/json", []byte(`{"a":1}`), true},
		{"broken json", "application/json", []byte(`{"a":`), false},
		{"png", "image/png", p.Bytes(), true},
		{"png called jpeg", "image/jpeg", p.Bytes(), false},
		{"not an image", "image/png", []byte("hello"), false},
		{"unknown type", "application/zip", []byte("PK"), false},
		{"too big", "text/plain", bytes.Repeat([]byte("a"), MaxFileBytes+1), false},
	} {
		out, err := CleanFile(c.typ, c.raw)
		if (err == nil) != c.ok || (c.ok && len(out) == 0) {
			t.Errorf("%s: err = %v", c.name, err)
		}
	}
}
