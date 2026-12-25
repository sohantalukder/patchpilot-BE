package tickets

import (
	"errors"
	"strings"
	"testing"
)

const digest = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestAttachment(t *testing.T) {
	ok := []struct{ name, ct string }{
		{"shot.png", "image/png"}, {"a.JPG", "image/jpeg"}, {"crash.log", "text/plain"}, {"x.json", "application/json"}, {"logs.zip", "application/zip"},
	}
	for _, c := range ok {
		if err := Attachment(c.name, c.ct, digest, 10); err != nil {
			t.Errorf("%s %s: %v", c.name, c.ct, err)
		}
	}
	bad := []struct {
		name, ct, sha string
		size          int64
	}{
		{"a.exe", "application/x-msdownload", digest, 10},
		{"a.png", "image/jpeg", digest, 10},
		{"../a.png", "image/png", digest, 10},
		{".png", "image/png", digest, 10},
		{"a\n.png", "image/png", digest, 10},
		{"a.png", "image/png", "ABC", 10},
		{"a.png", "image/png", digest, 0},
		{"a.png", "image/png", digest, MaxAttachmentBytes + 1},
		{strings.Repeat("a", 200) + ".png", "image/png", digest, 10},
	}
	for _, c := range bad {
		if err := Attachment(c.name, c.ct, c.sha, c.size); err == nil {
			t.Errorf("%q %s %d accepted", c.name, c.ct, c.size)
		}
	}
}

func TestCheck(t *testing.T) {
	cases := []struct {
		ct, body string
		ok       bool
	}{
		{"image/png", "\x89PNG\r\n\x1a\nrest", true},
		{"image/png", "MZ\x90\x00 not a png", false},
		{"image/jpeg", "\xff\xd8\xff\xe0", true},
		{"image/webp", "RIFF\x00\x00\x00\x00WEBPVP8 ", true},
		{"image/webp", "RIFF\x00\x00\x00\x00AVI ", false},
		{"application/pdf", "%PDF-1.7", true},
		{"application/zip", "PK\x03\x04", true},
		{"application/zip", "PK", false},
		{"text/plain", "line one\nline two", true},
		{"text/plain", "bin\x00ary", false},
		{"text/plain", "\xff\xfe", false},
		{"application/json", `{"a": 1}`, true},
		{"application/json", `{"a": `, false},
		{"image/gif", "GIF89a", false},
	}
	for _, c := range cases {
		err := Check(c.ct, strings.NewReader(c.body))
		if (err == nil) != c.ok || (err != nil && !errors.Is(err, ErrRejected)) {
			t.Errorf("Check(%s, %q) = %v, want ok=%v", c.ct, c.body, err, c.ok)
		}
	}
}

func TestSubjectAndBody(t *testing.T) {
	if _, err := Subject("  hi "); err == nil {
		t.Error("2-character subject accepted")
	}
	if s, err := Subject("  Crash on start  "); err != nil || s != "Crash on start" {
		t.Errorf("Subject = %q, %v", s, err)
	}
	if _, err := Body(strings.Repeat("x", MaxBody+1)); err == nil {
		t.Error("long body accepted")
	}
	if _, err := Body("   "); err == nil {
		t.Error("blank body accepted")
	}
}
