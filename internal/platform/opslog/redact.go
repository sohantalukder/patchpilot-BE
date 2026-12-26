package opslog

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// MaxBody is how much of each request and response body is kept.
const MaxBody = 64 << 10

const redacted = "[REDACTED]"

// headerAllowlist names the only request headers kept; Cookie,
// Authorization and signature headers never are.
var headerAllowlist = []string{
	"Accept", "Content-Type", "Content-Length", "Content-Encoding", "Connect-Protocol-Version", "Connect-Timeout-Ms",
	"Origin", "Referer", "User-Agent", "X-Forwarded-For", "X-Forwarded-Proto", "Idempotency-Key", "If-None-Match",
}

// secretKeyParts mark JSON keys and query parameters whose values are never kept.
var secretKeyParts = []string{"token", "secret", "password", "passwd", "signature", "private_key", "privatekey", "api_key", "apikey", "cookie", "session", "otp", "authorization", "credential"}

// secretValues are secret-shaped strings masked wherever they appear. A
// private key PEM block cut off before its END line (a truncated body) is
// masked to the end of its base64, which in JSON text includes escaped "\n".
var secretValues = regexp.MustCompile(`ppat_[A-Za-z0-9_\-]{8,}|ppwh_[A-Za-z0-9_\-]{8,}|pdl_[A-Za-z0-9_]{8,}|-----BEGIN [A-Z ]+-----[\s\S]*?-----END [A-Z ]+-----|-----BEGIN [A-Z ]*PRIVATE KEY-----(?:[A-Za-z0-9+/=\s]|\\[nr])*|eyJ[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,}\.[A-Za-z0-9_\-]{8,}`)

// Headers keeps the allowlisted request headers.
func Headers(h http.Header) map[string]string {
	out := map[string]string{}
	for _, name := range headerAllowlist {
		if v := h.Values(name); len(v) > 0 {
			out[name] = maskValues(strings.Join(v, ", "))
		}
	}
	return out
}

// Query redacts secret parameters and secret-shaped values in a raw query.
func Query(raw string) string {
	if raw == "" {
		return ""
	}
	vals, err := url.ParseQuery(raw)
	if err != nil {
		return redacted
	}
	for k := range vals {
		if secretKey(k) {
			vals[k] = []string{redacted}
			continue
		}
		for i, v := range vals[k] {
			vals[k][i] = maskValues(v)
		}
	}
	return clip(vals.Encode(), 4096)
}

// Body returns a body ready to store: JSON redacted by key and value, text
// masked by value, anything else described by its size. b holds at most
// MaxBody bytes; total is the body's full size.
func Body(contentType string, b []byte, total int64) (string, bool) {
	truncated := total > int64(len(b))
	if len(b) == 0 {
		return "", truncated
	}
	ct := strings.ToLower(contentType)
	switch {
	case strings.Contains(ct, "json"):
		if out, ok := redactJSON(b); ok {
			return out, truncated
		}
		return maskValues(validUTF8(b)), truncated
	case strings.HasPrefix(ct, "text/"), strings.Contains(ct, "x-www-form-urlencoded"), ct == "" && utf8.Valid(b):
		if strings.Contains(ct, "x-www-form-urlencoded") {
			return Query(string(b)), truncated
		}
		return maskValues(validUTF8(b)), truncated
	default:
		return "[binary " + itoa(total) + " bytes]", false
	}
}

// redactJSON walks a complete JSON document; a truncated one doesn't parse
// and falls back to value masking.
func redactJSON(b []byte) (string, bool) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return "", false
	}
	out, err := json.Marshal(walk(v))
	if err != nil {
		return "", false
	}
	return string(out), true
}

func walk(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			switch x.(type) {
			case map[string]any, []any:
				// An object under a secret-sounding key ("apiToken") is
				// described by its fields; its secret fields are masked inside.
				t[k] = walk(x)
			default:
				if secretKey(k) {
					t[k] = redacted
				} else {
					t[k] = walk(x)
				}
			}
		}
		return t
	case []any:
		for i, x := range t {
			t[i] = walk(x)
		}
		return t
	case string:
		return maskValues(t)
	default:
		return v
	}
}

func secretKey(k string) bool {
	k = strings.ToLower(k)
	for _, p := range secretKeyParts {
		if strings.Contains(k, p) {
			return true
		}
	}
	return false
}

func maskValues(s string) string { return secretValues.ReplaceAllString(s, redacted) }

// validUTF8 makes b storable as Postgres text: valid UTF-8 and no NUL bytes.
func validUTF8(b []byte) string {
	return strings.ReplaceAll(strings.ToValidUTF8(string(b), "\uFFFD"), "\x00", "")
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// Mask replaces secret-shaped values (tokens, keys, PEM blocks, JWTs) in s.
func Mask(s string) string { return maskValues(s) }
