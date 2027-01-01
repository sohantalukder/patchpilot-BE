package artifacts

import (
	"bufio"
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/sohantalukder/patchpilot/internal/signing"
)

// CheckResource reports whether r holds a file of the declared data resource
// content type (ADR-0028 §4): image signatures for PNG, JPEG and WebP, UTF-8
// JSON that parses, UTF-8 text, or SVG text that safeSVG accepts. The caller
// has already checked length (at most MaxDataBytes) and digest.
func CheckResource(contentType string, r io.Reader) (Content, error) {
	br := bufio.NewReaderSize(r, 64<<10)
	head, _ := br.Peek(12)
	mismatch := fmt.Errorf("%w: the file is not %s", ErrRejected, contentType)
	switch contentType {
	case "image/png", "image/jpeg", "image/webp":
		for _, t := range binaryAssets {
			if t.mediaType == contentType && len(head) >= t.at+len(t.prefix) && bytes.Equal(head[t.at:t.at+len(t.prefix)], t.prefix) &&
				(t.mediaType != "image/webp" || bytes.HasPrefix(head, []byte("RIFF"))) {
				return Content{MediaType: contentType}, nil
			}
		}
		return Content{}, mismatch
	case "text/plain":
		if _, err := checkText(br); err != nil {
			return Content{}, mismatch
		}
		return Content{MediaType: contentType}, nil
	case "application/json", "image/svg+xml":
		b, err := io.ReadAll(io.LimitReader(br, MaxDataBytes+1))
		if err != nil {
			return Content{}, err
		}
		if !utf8.Valid(b) || (contentType == "application/json" && !jsontext.Value(b).IsValid()) ||
			(contentType == "image/svg+xml" && !safeSVG(b)) {
			return Content{}, mismatch
		}
		return Content{MediaType: contentType, Screen: screenDoc(contentType, b)}, nil
	}
	return Content{}, fmt.Errorf("%w: content type %q is not allowed for data resources", ErrRejected, contentType)
}

// svgBanned are elements that run script, load other documents or carry CSS
// (which can fetch URLs); lower-cased local names, any namespace.
var svgBanned = map[string]bool{
	"script": true, "foreignobject": true, "style": true, "iframe": true, "embed": true, "object": true,
}

// svgAnimations can change another attribute over time; one aimed at href
// could point a link at a script URL after the check.
var svgAnimations = map[string]bool{"animate": true, "set": true, "animatetransform": true, "animatemotion": true}

// safeSVG reports whether b is well-formed XML whose root element is svg and
// that can't run script or reach outside the file: no element in svgBanned,
// no event-handler attribute (on*), every href or src a same-document
// fragment ("#id"), every url(...) in any attribute a fragment, no
// javascript:, data: or vbscript: anywhere in an attribute value, no
// animation of href, no processing instruction but the XML declaration and
// no DTD beyond a plain DOCTYPE (no internal subset, no entities). It reads
// encoding/xml tokens, never the raw text.
func safeSVG(b []byte) bool {
	dec := xml.NewDecoder(bytes.NewReader(b))
	root := ""
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return root == "svg"
		}
		if err != nil {
			return false
		}
		switch t := tok.(type) {
		case xml.ProcInst:
			if t.Target != "xml" {
				return false
			}
		case xml.Directive:
			d := strings.ToUpper(string(t))
			if !strings.HasPrefix(d, "DOCTYPE") || strings.ContainsAny(d, "[<") || strings.Contains(d, "ENTITY") {
				return false
			}
		case xml.StartElement:
			name := strings.ToLower(t.Name.Local)
			if root == "" {
				root = t.Name.Local
			}
			if svgBanned[name] || !safeSVGAttrs(name, t.Attr) {
				return false
			}
		}
	}
}

func safeSVGAttrs(element string, attrs []xml.Attr) bool {
	for _, a := range attrs {
		name := strings.ToLower(a.Name.Local)
		v := strings.ToLower(strings.Map(func(r rune) rune {
			if r <= ' ' {
				return -1
			}
			return r
		}, a.Value))
		switch {
		case strings.HasPrefix(name, "on"):
			return false
		case (name == "href" || name == "src") && !strings.HasPrefix(v, "#"):
			return false
		case svgAnimations[element] && name == "attributename" && strings.HasSuffix(v, "href"):
			return false
		case strings.Contains(v, "javascript:") || strings.Contains(v, "data:") || strings.Contains(v, "vbscript:"):
			return false
		}
		for rest := v; ; {
			i := strings.Index(rest, "url(")
			if i < 0 {
				break
			}
			rest = strings.TrimLeft(rest[i+4:], `"'`)
			if !strings.HasPrefix(rest, "#") {
				return false
			}
		}
	}
	return true
}

// screenDoc returns b when it is a JSON object with a top-level "ui" member and small enough to be a ui-v1 screen.
func screenDoc(contentType string, b []byte) []byte {
	if contentType != "application/json" || len(b) > signing.MaxScreenBytes {
		return nil
	}
	var top map[string]jsontext.Value
	if json.Unmarshal(b, &top) != nil {
		return nil
	}
	if _, ok := top["ui"]; !ok {
		return nil
	}
	return b
}
