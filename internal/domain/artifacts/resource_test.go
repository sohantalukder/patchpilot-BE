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
		{"svg with a gradient, a local use and a doctype", "image/svg+xml", []byte(`<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd">
<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"><defs><linearGradient id="g"/><circle id="c" r="2"/></defs>
<rect fill="url(#g)" style="fill: url( '#g' )" opacity="0.5"/><use xlink:href="#c"/><a href="#c"><text>hi</text></a><animate attributeName="opacity" to="1"/></svg>`), true},
		{"svg with onload", "image/svg+xml", []byte(`<svg onload="alert(1)"/>`), false},
		{"svg with an upper-case handler in a namespace", "image/svg+xml", []byte(`<svg xmlns:x="urn:x"><rect x:OnClick="alert(1)"/></svg>`), false},
		{"svg with a javascript link", "image/svg+xml", []byte(`<svg><a href="javascript:alert(1)"><rect/></a></svg>`), false},
		{"svg with a spaced-out javascript link", "image/svg+xml", []byte(`<svg><a href=" java&#x09;script:alert(1)"><rect/></a></svg>`), false},
		{"svg with an external xlink:href", "image/svg+xml", []byte(`<svg xmlns:xlink="http://www.w3.org/1999/xlink"><image xlink:href="https://evil.example/x.png"/></svg>`), false},
		{"svg with a data: image", "image/svg+xml", []byte(`<svg><image href="data:image/svg+xml;base64,PHN2Zy8+"/></svg>`), false},
		{"svg with a relative href", "image/svg+xml", []byte(`<svg><use href="other.svg#a"/></svg>`), false},
		{"svg with src", "image/svg+xml", []byte(`<svg><image src="x.png"/></svg>`), false},
		{"svg with an external url() in a style attribute", "image/svg+xml", []byte(`<svg><rect style="fill:url(https://evil.example/a)"/></svg>`), false},
		{"svg with an external url() in fill", "image/svg+xml", []byte(`<svg><rect fill="url('http://evil.example/#g')"/></svg>`), false},
		{"svg with a data: value elsewhere", "image/svg+xml", []byte(`<svg><rect filter="data:x"/></svg>`), false},
		{"svg with style", "image/svg+xml", []byte(`<svg><style>@import url(x.css)</style></svg>`), false},
		{"svg with iframe", "image/svg+xml", []byte(`<svg><iframe/></svg>`), false},
		{"svg with embed", "image/svg+xml", []byte(`<svg><embed/></svg>`), false},
		{"svg with object", "image/svg+xml", []byte(`<svg><object/></svg>`), false},
		{"svg with use pointing outside", "image/svg+xml", []byte(`<svg><use href="https://evil.example/s.svg#a"/></svg>`), false},
		{"svg with animate on href", "image/svg+xml", []byte(`<svg><a href="#x"><animate attributeName="href" to="javascript:alert(1)"/></a></svg>`), false},
		{"svg with set on xlink:href", "image/svg+xml", []byte(`<svg><a href="#x"><set attributeName="xlink:href" to="#y"/></a></svg>`), false},
		{"svg with a stylesheet instruction", "image/svg+xml", []byte(`<?xml-stylesheet href="x.css"?><svg/>`), false},
		{"svg with entities", "image/svg+xml", []byte(`<!DOCTYPE svg [<!ENTITY a "b">]><svg>&a;</svg>`), false},
		{"svg with an external entity", "image/svg+xml", []byte(`<!DOCTYPE svg SYSTEM "x.dtd" [<!ENTITY x SYSTEM "file:///etc/passwd">]><svg/>`), false},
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
