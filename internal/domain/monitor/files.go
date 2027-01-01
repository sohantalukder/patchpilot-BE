package monitor

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"unicode/utf8"
)

// maxFileSide is the largest image side an attached file may have.
const maxFileSide = 4096

// CleanFile checks an attached file against its declared type and returns what is stored (ADR-0051 §3): text as
// valid UTF-8 without NUL, JSON that parses, and images drawn again in their own format, which drops any metadata.
func CleanFile(contentType string, raw []byte) ([]byte, error) {
	if len(raw) == 0 || len(raw) > MaxFileBytes {
		return nil, errors.New("the file is empty or over 256 KiB")
	}
	switch contentType {
	case "text/plain":
		if !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
			return nil, errors.New("not UTF-8 text")
		}
		return raw, nil
	case "application/json":
		v := jsontext.Value(bytes.Clone(raw))
		if !v.IsValid() {
			return nil, errors.New("not valid JSON")
		}
		return raw, nil
	case "image/png", "image/jpeg":
		cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
		if err != nil || "image/"+format != contentType {
			return nil, errors.New("not a readable image of its declared type")
		}
		if cfg.Width > maxFileSide || cfg.Height > maxFileSide {
			return nil, errors.New("the image is over 4096 pixels on a side")
		}
		img, _, err := image.Decode(bytes.NewReader(raw))
		if err != nil {
			return nil, errors.New("not a readable image")
		}
		var out bytes.Buffer
		if format == "png" {
			err = png.Encode(&out, img)
		} else {
			err = jpeg.Encode(&out, img, &jpeg.Options{Quality: 85})
		}
		if err != nil {
			return nil, err
		}
		if out.Len() > MaxFileBytes {
			return nil, errors.New("the image is over 256 KiB once drawn again")
		}
		return out.Bytes(), nil
	}
	return nil, errors.New("a type files can't have")
}
