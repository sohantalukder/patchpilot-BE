package websession

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestPlainHTTPCookieKeepsEverythingButSecure(t *testing.T) {
	prod := CustomerCookie.Issue("tok", time.Hour)
	if !strings.HasPrefix(prod, "__Host-pp_session=tok") || !strings.Contains(prod, "Secure") {
		t.Fatalf("production cookie = %q", prod)
	}
	plain := CustomerCookie.PlainHTTP()
	got := plain.Issue("tok", time.Hour)
	for _, want := range []string{"pp_session=tok", "Path=/", "HttpOnly", "SameSite=Lax"} {
		if !strings.Contains(got, want) {
			t.Errorf("plain cookie %q lacks %s", got, want)
		}
	}
	if strings.Contains(got, "Secure") || strings.Contains(got, "__Host-") || strings.Contains(got, "Domain") {
		t.Errorf("plain cookie %q is Secure, prefixed or domain-wide", got)
	}
	h := http.Header{"Cookie": {"pp_session=tok"}}
	if plain.Read(h) != "tok" || CustomerCookie.Read(h) != "" {
		t.Error("each cookie must read only its own name")
	}
	if StaffCookie.PlainHTTP().Issue("t", time.Minute) == "" || !strings.Contains(StaffCookie.PlainHTTP().Issue("t", time.Minute), "SameSite=Strict") {
		t.Error("the staff cookie must stay SameSite=Strict")
	}
}
