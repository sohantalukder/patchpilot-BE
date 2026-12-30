package monitor

import (
	"regexp"
	"strings"
	"unicode"
)

// redacted replaces a value whose key names a secret, or a secret found in text.
const redacted = "[redacted]"

// Value patterns from monitor-v1's redaction table, applied in this order.
// All are RE2, so they run in linear time.
var (
	jwtPattern    = regexp.MustCompile(`eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`)
	authPattern   = regexp.MustCompile(`(?i)\b(bearer|basic)\s+[A-Za-z0-9._~+/=-]{16,}`)
	tokenPattern  = regexp.MustCompile(`\b(ppat|ppwh|pdl|ppmt)_[A-Za-z0-9_.-]{8,}`)
	emailPattern  = regexp.MustCompile(`[A-Za-z0-9._%+-]{1,64}@[A-Za-z0-9.-]{1,253}\.[A-Za-z]{2,24}`)
	urlPattern    = regexp.MustCompile(`https?://[^\s"'<>]+`)
	digitsPattern = regexp.MustCompile(`[0-9](?:[ -]?[0-9])*`)
)

// secretWords are the key words that make a value [redacted].
var secretWords = map[string]bool{
	"token": true, "secret": true, "password": true, "passwd": true, "pwd": true, "signature": true, "cookie": true,
	"otp": true, "pin": true, "cvv": true, "authorization": true, "auth": true, "credential": true, "credentials": true,
	"apikey": true, "privatekey": true,
}

// secretKey reports whether an attribute or tag key names a secret: one of its
// words, split at non-alphanumerics and lower-to-upper changes, is in
// secretWords, or "api" or "private" is directly followed by "key".
func secretKey(key string) bool {
	var words []string
	var cur []rune
	var prev rune
	flush := func() {
		if len(cur) > 0 {
			words = append(words, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	for _, r := range key {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			flush()
		case unicode.IsUpper(r) && unicode.IsLower(prev):
			flush()
			cur = append(cur, r)
		default:
			cur = append(cur, r)
		}
		prev = r
	}
	flush()
	for i, w := range words {
		if secretWords[w] || ((w == "api" || w == "private") && i+1 < len(words) && words[i+1] == "key") {
			return true
		}
	}
	return false
}

// redactText replaces the secrets monitor-v1 lists wherever they occur in s.
func redactText(s string) string {
	s = jwtPattern.ReplaceAllString(s, redacted)
	s = redactPEM(s)
	s = authPattern.ReplaceAllString(s, "$1 "+redacted)
	s = tokenPattern.ReplaceAllString(s, redacted)
	s = emailPattern.ReplaceAllString(s, "[email]")
	s = urlPattern.ReplaceAllStringFunc(s, func(u string) string {
		if i := strings.IndexAny(u, "?#"); i >= 0 {
			return u[:i]
		}
		return u
	})
	return digitsPattern.ReplaceAllStringFunc(s, func(run string) string {
		if isCard(run) {
			return "[card]"
		}
		return run
	})
}

// redactPEM replaces each block from "-----BEGIN " through the end of its
// next "-----END " line, or to the end of s when there is none.
func redactPEM(s string) string {
	for {
		i := strings.Index(s, "-----BEGIN ")
		if i < 0 {
			return s
		}
		rest := s[i+len("-----BEGIN "):]
		j := strings.Index(rest, "-----END ")
		if j < 0 {
			return s[:i] + redacted
		}
		end := rest[j:]
		if k := strings.IndexByte(end, '\n'); k >= 0 {
			end = end[k:]
		} else {
			end = ""
		}
		s = s[:i] + redacted + end
	}
}

// isCard reports whether a maximal run of digits, single spaces and hyphens
// is a card number: 14 to 19 digits, or exactly 13 when written in groups,
// passing the Luhn check as a whole.
func isCard(run string) bool {
	digits := make([]int, 0, len(run))
	for i := 0; i < len(run); i++ {
		if c := run[i]; c >= '0' && c <= '9' {
			digits = append(digits, int(c-'0'))
		}
	}
	grouped := len(digits) != len(run)
	if n := len(digits); n < 13 || n > 19 || (n == 13 && !grouped) {
		return false
	}
	sum := 0
	for i := range digits {
		d := digits[len(digits)-1-i]
		if i%2 == 1 {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
	}
	return sum%10 == 0
}

// Frame and header lines of a raw platform trace, which redaction leaves alone.
var traceKeepPattern = regexp.MustCompile(`^\s*(at\s|#\d+\s)|^\*\*\* \*\*\*|^(pid|os|build_id|isolate_dso_base|vm_dso_base|isolate_instructions|vm_instructions): `)

// redactTrace redacts each line of a raw trace that is not a frame or header line.
func redactTrace(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if !traceKeepPattern.MatchString(l) {
			lines[i] = redactText(l)
		}
	}
	return strings.Join(lines, "\n")
}
