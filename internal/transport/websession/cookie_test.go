package websession

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestCookiesAreHostOnlySecureHTTPOnly(t *testing.T) {
	for _, c := range []Cookie{CustomerCookie, StaffCookie} {
		set := c.Issue("tok", time.Hour)
		for _, want := range []string{c.Name + "=tok", "Path=/", "Max-Age=3600", "HttpOnly", "Secure"} {
			if !strings.Contains(set, want) {
				t.Errorf("%s: %q lacks %q", c.Name, set, want)
			}
		}
		if !strings.HasPrefix(c.Name, "__Host-") || strings.Contains(set, "Domain=") {
			t.Errorf("%s must be a __Host- cookie without Domain: %q", c.Name, set)
		}
		if got := c.Read(http.Header{"Cookie": {c.Name + "=tok"}}); got != "tok" {
			t.Errorf("%s: Read = %q", c.Name, got)
		}
		if clear := c.Clear(); !strings.Contains(clear, "Max-Age=0") || !strings.Contains(clear, c.Name+"=;") {
			t.Errorf("%s: Clear = %q", c.Name, clear)
		}
	}
}

func TestStaffCookieIsStrictAndSeparate(t *testing.T) {
	if !strings.Contains(StaffCookie.Issue("t", time.Minute), "SameSite=Strict") {
		t.Fatal("staff cookie must be SameSite=Strict (ADR-0003)")
	}
	if !strings.Contains(CustomerCookie.Issue("t", time.Minute), "SameSite=Lax") {
		t.Fatal("customer cookie must be SameSite=Lax")
	}
	if StaffCookie.Name == CustomerCookie.Name {
		t.Fatal("staff and customer cookies must have different names")
	}
	if got := StaffCookie.Read(http.Header{"Cookie": {CustomerCookie.Name + "=tok"}}); got != "" {
		t.Fatalf("staff cookie read a customer cookie: %q", got)
	}
}
