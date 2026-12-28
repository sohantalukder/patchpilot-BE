package contact

import (
	"bytes"
	"strings"
	"testing"
)

func TestClean(t *testing.T) {
	ok := Form{Name: "  Ada  ", Email: " Ada@Example.com ", Topic: "security", Message: " hi "}
	got, err := ok.Clean()
	if err != nil || got.Name != "Ada" || got.Email != "ada@example.com" || got.Message != "hi" {
		t.Fatalf("Clean = %+v, %v", got, err)
	}
	for name, f := range map[string]Form{
		"no name":           {Email: "a@b.co", Topic: "other", Message: "x"},
		"name on two lines": {Name: "A\nB", Email: "a@b.co", Topic: "other", Message: "x"},
		"long name":         {Name: strings.Repeat("a", 101), Email: "a@b.co", Topic: "other", Message: "x"},
		"display name":      {Name: "A", Email: "A <a@b.co>", Topic: "other", Message: "x"},
		"no domain dot":     {Name: "A", Email: "a@localhost", Topic: "other", Message: "x"},
		"header injection":  {Name: "A", Email: "a@b.co\r\nBcc: c@d.co", Topic: "other", Message: "x"},
		"topic":             {Name: "A", Email: "a@b.co", Topic: "jobs", Message: "x"},
		"empty message":     {Name: "A", Email: "a@b.co", Topic: "other", Message: "  "},
		"long message":      {Name: "A", Email: "a@b.co", Topic: "other", Message: strings.Repeat("a", 5001)},
		"NUL":               {Name: "A", Email: "a@b.co", Topic: "other", Message: "a\x00"},
	} {
		if _, err := f.Clean(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if !(Form{Website: "x"}).IsBot() || (Form{}).IsBot() {
		t.Error("honeypot check is wrong")
	}
}

func TestToken(t *testing.T) {
	raw, hash := NewToken()
	if len(raw) != 43 {
		t.Fatalf("token %q is not 32 bytes in base64url", raw)
	}
	got, ok := TokenHash(raw)
	if !ok || !bytes.Equal(got, hash) {
		t.Fatal("the link's token does not hash to the stored hash")
	}
	for _, bad := range []string{"", "short", raw + "A", strings.Repeat("!", 43)} {
		if _, ok := TokenHash(bad); ok {
			t.Errorf("TokenHash(%q) accepted", bad)
		}
	}
}
