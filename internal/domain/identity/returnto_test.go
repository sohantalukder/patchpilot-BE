package identity

import (
	"strings"
	"testing"
)

func TestSafeReturnTo(t *testing.T) {
	tests := map[string]string{
		"":                                     "/",
		"/":                                    "/",
		"/apps/123?tab=releases":               "/apps/123?tab=releases",
		"//evil.example/x":                     "/",
		"https://evil.example/":                "/",
		"evil.example":                         "/",
		"/\\evil.example":                      "/",
		"/path\nSet-Cookie: x=1":               "/",
		"javascript:alert(1)":                  "/",
		"/" + strings.Repeat("a", maxReturnTo): "/",
	}
	for in, want := range tests {
		if got := SafeReturnTo(in); got != want {
			t.Errorf("SafeReturnTo(%q) = %q, want %q", in, got, want)
		}
	}
}
