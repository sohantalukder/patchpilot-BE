package artifacts

import (
	"bytes"
	"errors"
	"testing"
)

func TestCheckResource(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n rest")
	svg := []byte(`<?xml version="1.0"?><!-- logo --><svg xmlns="http://www.w3.org/2000/svg"><rect/></svg>`)
	for _, tc := range []struct {
		name, contentType string
		data              []byte
		ok                bool
	}{
		{"png", "image/png", png, true},
		{"jpeg", "image/jpeg", []byte("\xff\xd8\xff\xe0 rest"), true},
		{"webp", "image/webp", []byte("RIFF\x10\x00\x00\x00WEBPVP8 "), true},
		{"json", "application/json", []byte(`{"a":[1,2,"✓"]}`), true},
		{"text", "text/plain", []byte("hello\n"), true},
		{"svg", "image/svg+xml", svg, true},
		{"png declared as jpeg", "image/jpeg", png, false},
		{"text declared as png", "image/png", []byte("not an image"), false},
		{"gif declared as webp", "image/webp", []byte("GIF89a rest"), false},
		{"broken json", "application/json", []byte(`{"a":`), false},
		{"json with a repeated key", "application/json", []byte(`{"a":1,"a":2}`), false},
		{"hermes bytecode as text", "text/plain", hermes(hermesMagic, 96), false},
		{"script as text", "text/plain", []byte("#!/bin/sh\necho hi\n"), false},
		{"html as svg", "image/svg+xml", []byte(`<html><body/></html>`), false},
		{"svg with a script", "image/svg+xml", []byte(`<svg><script>alert(1)</script></svg>`), false},
		{"svg with foreignObject", "image/svg+xml", []byte(`<svg><foreignObject/></svg>`), false},
		{"type not allowed", "application/javascript", []byte("alert(1)"), false},
	} {
		c, err := CheckResource(tc.contentType, bytes.NewReader(tc.data))
		if tc.ok && (err != nil || c.MediaType != tc.contentType) {
			t.Errorf("%s: %+v, %v", tc.name, c, err)
		}
		if !tc.ok && !errors.Is(err, ErrRejected) {
			t.Errorf("%s: accepted (%v)", tc.name, err)
		}
	}
}
