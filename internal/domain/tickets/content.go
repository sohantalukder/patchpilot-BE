package tickets

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// ErrRejected reports bytes that are not what the customer declared. The
// message is safe to show.
var ErrRejected = errors.New("rejected")

// magic is the leading bytes of each binary type; at is their offset.
var magic = map[string][]struct {
	prefix []byte
	at     int
}{
	"image/png":       {{[]byte("\x89PNG\r\n\x1a\n"), 0}},
	"image/jpeg":      {{[]byte("\xff\xd8\xff"), 0}},
	"image/webp":      {{[]byte("RIFF"), 0}, {[]byte("WEBP"), 8}},
	"application/pdf": {{[]byte("%PDF-"), 0}},
	"application/zip": {{[]byte("PK\x03\x04"), 0}},
}

// Check reads all of r (at most MaxAttachmentBytes) and returns an error
// wrapping ErrRejected when the bytes are not contentType.
func Check(contentType string, r io.Reader) error {
	b, err := io.ReadAll(io.LimitReader(r, MaxAttachmentBytes+1))
	if err != nil {
		return err
	}
	if len(b) > MaxAttachmentBytes {
		return reject("the file is larger than 10 MiB")
	}
	switch contentType {
	case "text/plain":
		if !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
			return reject("the file is not UTF-8 text")
		}
		return nil
	case "application/json":
		if !json.Valid(b) {
			return reject("the file is not valid JSON")
		}
		return nil
	}
	parts, ok := magic[contentType]
	if !ok {
		return reject("this file type is not accepted")
	}
	for _, p := range parts {
		if len(b) < p.at+len(p.prefix) || !bytes.Equal(b[p.at:p.at+len(p.prefix)], p.prefix) {
			return reject("the file's contents are not " + contentType)
		}
	}
	return nil
}

// Reason is the customer-facing reason of a rejection.
func Reason(err error) string { return strings.TrimPrefix(err.Error(), ErrRejected.Error()+": ") }

func reject(why string) error { return fmt.Errorf("%w: %s", ErrRejected, why) }
