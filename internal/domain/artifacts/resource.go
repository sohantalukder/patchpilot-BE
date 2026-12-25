package artifacts

import (
	"bufio"
	"bytes"
	"encoding/json/jsontext"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// CheckResource reports whether r holds a file of the declared data resource
// content type (ADR-0028 §4): image signatures for PNG, JPEG and WebP, UTF-8
// JSON that parses, UTF-8 text, or SVG text whose root element is svg and
// that has no script or foreignObject element. The caller has already
// checked length (at most MaxDataBytes) and digest.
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
		return Content{MediaType: contentType}, nil
	}
	return Content{}, fmt.Errorf("%w: content type %q is not allowed for data resources", ErrRejected, contentType)
}

// safeSVG reports whether b is well-formed XML whose root element is svg,
// with no script or foreignObject element anywhere.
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
		if el, ok := tok.(xml.StartElement); ok {
			if root == "" {
				root = el.Name.Local
			}
			if name := strings.ToLower(el.Name.Local); name == "script" || name == "foreignobject" {
				return false
			}
		}
	}
}
