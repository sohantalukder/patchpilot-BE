package opslog

import (
	"net/http"
	"strings"
	"testing"
)

func TestHeadersKeepOnlyTheAllowlist(t *testing.T) {
	h := http.Header{}
	h.Set("Cookie", "__Host-pp_session=abc")
	h.Set("Authorization", "Bearer ppat_abcdefghijklmnop")
	h.Set("Paddle-Signature", "ts=1;h1=deadbeef")
	h.Set("Content-Type", "application/json")
	h.Set("Referer", "https://x.test/?t=ppat_abcdefghijklmnop")
	got := Headers(h)
	if _, ok := got["Cookie"]; ok || got["Authorization"] != "" || got["Paddle-Signature"] != "" {
		t.Fatalf("secret headers kept: %v", got)
	}
	if got["Content-Type"] != "application/json" || strings.Contains(got["Referer"], "ppat_") {
		t.Fatalf("headers = %v", got)
	}
}

func TestBodyRedactsSecretsAtAnyDepth(t *testing.T) {
	in := `{"organizationId":"o1","token":"ppat_secretvalue123","nested":{"clientSecret":"s","list":[{"password":"p"},{"note":"key pdl_sdbx_apikey_abcdefgh in text"},{"note":"ppwh_webhooksecretvalue"}]},"n":12}`
	out, truncated := Body("application/json", []byte(in), int64(len(in)))
	for _, leak := range []string{"ppat_secretvalue123", `"s"`, `"p"`, "pdl_sdbx_apikey_abcdefgh", "ppwh_webhooksecretvalue"} {
		if strings.Contains(out, leak) {
			t.Fatalf("leaked %s: %s", leak, out)
		}
	}
	if truncated || !strings.Contains(out, `"organizationId":"o1"`) || !strings.Contains(out, `"n":12`) {
		t.Fatalf("body = %s (truncated %v)", out, truncated)
	}
}

func TestBodyWalksIntoObjectsUnderSecretKeys(t *testing.T) {
	in := `{"apiToken":{"name":"CI","prefix":"ppat_ab","tokenHash":"deadbeef"},"secret":"ppat_abcdefghijklmnopqrstuv"}`
	out, _ := Body("application/json", []byte(in), int64(len(in)))
	if !strings.Contains(out, `"name":"CI"`) || strings.Contains(out, "deadbeef") || strings.Contains(out, "ppat_abcdefghijklmnopqrstuv") {
		t.Fatalf("body = %s", out)
	}
}

func TestBodyFallsBackWhenTruncatedAndDescribesBinary(t *testing.T) {
	cut := []byte(`{"note":"ppat_abcdefghijklmnop and more`)
	out, truncated := Body("application/json", cut, 999999)
	if !truncated || strings.Contains(out, "ppat_") {
		t.Fatalf("truncated JSON = %q %v", out, truncated)
	}
	out, truncated = Body("application/proto", []byte{0, 1, 2}, 3)
	if out != "[binary 3 bytes]" || truncated {
		t.Fatalf("binary = %q %v", out, truncated)
	}
	out, _ = Body("text/plain", []byte("a\x00b -----BEGIN PRIVATE KEY-----\nMIIB\n-----END PRIVATE KEY-----"), 60)
	if strings.Contains(out, "\x00") || strings.Contains(out, "MIIB") {
		t.Fatalf("text = %q", out)
	}
}

func TestQueryRedactsSecretParameters(t *testing.T) {
	got := Query("returnTo=%2Forgs&access_token=abc&state=eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.c2lnbmF0dXJlMTIz")
	if strings.Contains(got, "abc") || strings.Contains(got, "eyJ") || !strings.Contains(got, "returnTo=%2Forgs") {
		t.Fatalf("query = %s", got)
	}
}

func TestFingerprintIgnoresNumbers(t *testing.T) {
	a := Fingerprint("index 3 out of range", "main.f()\n\tf.go:10\nmain.g()")
	b := Fingerprint("index 7 out of range", "main.f()\n\tf.go:10\nmain.g()")
	if a != b || len(a) != 16 || a == Fingerprint("other", "") {
		t.Fatalf("fingerprints %s %s", a, b)
	}
}
