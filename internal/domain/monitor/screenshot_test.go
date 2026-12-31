package monitor

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func testJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	img.Set(1, 1, color.RGBA{R: 200, A: 255})
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// withComment adds a COM segment after SOI, standing in for EXIF or other metadata.
func withComment(raw []byte, text string) []byte {
	seg := append([]byte{0xFF, 0xFE, 0, byte(len(text) + 2)}, text...)
	return append(append(append([]byte{}, raw[:2]...), seg...), raw[2:]...)
}

func TestReencodeScreenshot(t *testing.T) {
	raw := withComment(testJPEG(t, 40, 80), "GPS 51.5,-0.1")
	out, err := ReencodeScreenshot(append(raw, []byte("<html>trailing</html>")...), 40, 80)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte("GPS")) || bytes.Contains(out, []byte("<html>")) {
		t.Error("the stored image kept the upload's metadata or trailing bytes")
	}
	if cfg, err := jpeg.DecodeConfig(bytes.NewReader(out)); err != nil || cfg.Width != 40 || cfg.Height != 80 {
		t.Errorf("stored image = %+v, %v; want a 40x80 JPEG", cfg, err)
	}

	var p bytes.Buffer
	_ = png.Encode(&p, image.NewRGBA(image.Rect(0, 0, 4, 4)))
	for name, c := range map[string]struct {
		raw  []byte
		w, h int
	}{
		"PNG":          {p.Bytes(), 4, 4},
		"other size":   {testJPEG(t, 40, 80), 40, 81},
		"over 1280":    {testJPEG(t, 1281, 10), 1281, 10},
		"cut short":    {testJPEG(t, 40, 80)[:60], 40, 80},
		"not an image": {[]byte{0xFF, 0xD8, 0xFF, 'x'}, 1, 1},
	} {
		if _, err := ReencodeScreenshot(c.raw, c.w, c.h); err == nil {
			t.Errorf("%s: accepted, want refused", name)
		}
	}
}
