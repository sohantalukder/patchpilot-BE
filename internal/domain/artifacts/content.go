package artifacts

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"
)

// ErrRejected reports content that does not match its declared kind. The
// message is safe to show to the customer.
var ErrRejected = errors.New("rejected")

// Content is what the check learned from the bytes.
type Content struct {
	MediaType string
	// BytecodeVersion is set for Hermes bundles.
	BytecodeVersion *int32
	// Screen holds a JSON resource that looks like a ui-v1 screen (a top-level "ui" member, at most
	// signing.MaxScreenBytes), kept so customer-api can check and preview screens without reading storage (ADR-0035).
	Screen []byte
}

// hermesMagic starts every Hermes bytecode file (little-endian uint64,
// hermes/include/hermes/BCGen/HBC/BytecodeFileFormat.h).
const hermesMagic uint64 = 0x1F1903C103BC1FC6

// binaryAssets are the allowed binary asset types, by leading bytes.
var binaryAssets = []struct {
	prefix    []byte
	at        int
	mediaType string
}{
	{[]byte("\x89PNG\r\n\x1a\n"), 0, "image/png"},
	{[]byte("\xff\xd8\xff"), 0, "image/jpeg"},
	{[]byte("GIF87a"), 0, "image/gif"},
	{[]byte("GIF89a"), 0, "image/gif"},
	{[]byte("WEBP"), 8, "image/webp"}, // after "RIFF" and a length
	{[]byte("\x00\x01\x00\x00"), 0, "font/ttf"},
	{[]byte("true"), 0, "font/ttf"},
	{[]byte("OTTO"), 0, "font/otf"},
	{[]byte("wOFF"), 0, "font/woff"},
	{[]byte("wOF2"), 0, "font/woff2"},
}

// Check reports whether r holds an allowed file of the declared kind
// (ADR-0013 §2). It looks only at leading bytes and, for text, reads to the
// end to check UTF-8. The caller has already checked length and digest.
func Check(kind Kind, r io.Reader) (Content, error) {
	br := bufio.NewReaderSize(r, 64<<10)
	head, _ := br.Peek(12)
	switch kind {
	case HermesBundle:
		if len(head) < 12 || binary.LittleEndian.Uint64(head) != hermesMagic {
			return Content{}, fmt.Errorf("%w: not Hermes bytecode (plain JavaScript and other files are not accepted as a bundle)", ErrRejected)
		}
		v := int32(binary.LittleEndian.Uint32(head[8:]))
		return Content{MediaType: "application/vnd.hermes-bytecode", BytecodeVersion: &v}, nil
	case Asset:
		if len(head) >= 8 && binary.LittleEndian.Uint64(head) == hermesMagic {
			return Content{}, fmt.Errorf("%w: Hermes bytecode is only accepted as a bundle", ErrRejected)
		}
		for _, t := range binaryAssets {
			if len(head) >= t.at+len(t.prefix) && bytes.Equal(head[t.at:t.at+len(t.prefix)], t.prefix) &&
				(t.mediaType != "image/webp" || bytes.HasPrefix(head, []byte("RIFF"))) {
				return Content{MediaType: t.mediaType}, nil
			}
		}
		return checkText(br)
	}
	return Content{}, fmt.Errorf("%w: unknown kind %q", ErrRejected, kind)
}

// checkText accepts UTF-8 text without control characters (other than tab,
// newline, carriage return and form feed) that is not a script.
// shortcut: no audio, video or archive assets until a customer needs them.
func checkText(br *bufio.Reader) (Content, error) {
	unsupported := fmt.Errorf("%w: unsupported asset type (allowed: PNG, JPEG, GIF, WebP, TTF, OTF, WOFF, WOFF2, UTF-8 text)", ErrRejected)
	if head, _ := br.Peek(2); bytes.Equal(head, []byte("#!")) {
		return Content{}, unsupported
	}
	for {
		c, size, err := br.ReadRune()
		if errors.Is(err, io.EOF) {
			return Content{MediaType: "text/plain; charset=utf-8"}, nil
		}
		if err != nil {
			return Content{}, err
		}
		if (c < 0x20 && c != '\t' && c != '\n' && c != '\r' && c != '\f') || c == 0x7f || (c == utf8.RuneError && size == 1) {
			return Content{}, unsupported
		}
	}
}
