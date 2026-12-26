package appstore

import (
	"bytes"
	"context"
	"testing"
)

func TestUploadPartNeedsHTTPS(t *testing.T) {
	c := &Client{}
	b := BuildUpload{File: bytes.NewReader([]byte("ipa")), Size: 3}
	for _, u := range []string{"http://example.com/part", "file:///etc/passwd", "//example.com/part", "https:///nohost"} {
		if err := c.uploadPart(context.Background(), b, uploadOperation{URL: u, Length: 3}); err == nil {
			t.Errorf("%s was accepted", u)
		}
	}
	if err := c.uploadPart(context.Background(), b, uploadOperation{URL: "https://example.com/part", Offset: 2, Length: 2}); err == nil {
		t.Error("a part past the end of the file was accepted")
	}
}
