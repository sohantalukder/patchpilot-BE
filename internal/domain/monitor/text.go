package monitor

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// clean applies monitor-v1's string rules: U+0000 becomes U+FFFD, other
// control characters except tab and line feed and every format character
// (Unicode Cc and Cf) are removed, and the result is cut to at most max bytes
// of UTF-8 on a character boundary. Invalid UTF-8 already became U+FFFD in the decoder.
func clean(s string, max int) string {
	needs := len(s) > max
	for _, r := range s {
		if r == 0 || (unicode.IsControl(r) && r != '\t' && r != '\n') || unicode.Is(unicode.Cf, r) {
			needs = true
			break
		}
	}
	if !needs {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == 0:
			r = utf8.RuneError
		case r == '\t', r == '\n':
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			continue
		}
		if b.Len()+utf8.RuneLen(r) > max {
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}
