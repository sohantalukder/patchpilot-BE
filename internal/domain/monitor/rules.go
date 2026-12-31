package monitor

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Grouping rules (docs/plans/sentry-parity.md, S1 slice 7): one rule a line,
// applied in order to each new error before it is grouped. Blank lines and
// lines starting with # are skipped.
//
//	type:NetworkError message:*timeout* -> network-timeout
//	module:com.example.* +app
//	file:*/vendor/* -app
//
// A fingerprint rule (matchers on type and message, then "->" and one to
// eight comma-separated parts, {{default}} among them if wanted) gives a
// matching error that fingerprint, unless the app sent one. A frame rule
// (matchers on module, function and file, then +app or -app) marks every
// matching frame as the app's own or not. Matchers are globs: * any text,
// ? one character, case-sensitive.

// MaxRulesBytes is the longest rules text an app keeps.
const MaxRulesBytes = 8192

// Rule is one parsed grouping rule.
type Rule struct {
	match       map[string]*regexp.Regexp
	fingerprint []string
	inApp       *bool
}

var (
	fingerprintKeys = map[string]bool{"type": true, "message": true}
	frameKeys       = map[string]bool{"module": true, "function": true, "file": true}
)

// ParseRules reads an app's rules; an error names the line at fault.
func ParseRules(text string) ([]Rule, error) {
	if len(text) > MaxRulesBytes || !utf8.ValidString(text) {
		return nil, fmt.Errorf("rules are at most %d bytes of text", MaxRulesBytes)
	}
	var out []Rule
	for n, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		r, err := parseRule(line)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", n+1, err)
		}
		out = append(out, r)
	}
	if len(out) > 100 {
		return nil, fmt.Errorf("at most 100 rules")
	}
	return out, nil
}

func parseRule(line string) (Rule, error) {
	r := Rule{match: map[string]*regexp.Regexp{}}
	matchers, action := line, ""
	if lhs, rhs, ok := strings.Cut(line, "->"); ok {
		matchers, action = lhs, rhs
		for _, part := range strings.Split(rhs, ",") {
			if p := strings.TrimSpace(part); p != "" {
				r.fingerprint = append(r.fingerprint, p)
			}
		}
		if len(r.fingerprint) == 0 || len(r.fingerprint) > 8 {
			return Rule{}, fmt.Errorf("a fingerprint is 1 to 8 comma-separated parts after ->")
		}
		for _, p := range r.fingerprint {
			if len(p) > 128 {
				return Rule{}, fmt.Errorf("a fingerprint part is at most 128 bytes")
			}
		}
	}
	keys := fingerprintKeys
	if action == "" {
		keys = frameKeys
		if f := strings.Fields(matchers); !strings.Contains(" "+strings.Join(f, " ")+" ", " +app ") && !strings.Contains(" "+strings.Join(f, " ")+" ", " -app ") {
			return Rule{}, fmt.Errorf("a frame rule ends with +app or -app; a fingerprint rule has -> and a fingerprint")
		}
	}
	for _, f := range strings.Fields(matchers) {
		if action == "" && (f == "+app" || f == "-app") {
			on := f == "+app"
			r.inApp = &on
			continue
		}
		k, v, ok := strings.Cut(f, ":")
		if !ok || v == "" {
			return Rule{}, fmt.Errorf("%q is not key:glob, +app or -app", f)
		}
		if !keys[k] {
			if action == "" {
				return Rule{}, fmt.Errorf("a frame rule matches module, function or file, not %q", k)
			}
			return Rule{}, fmt.Errorf("a fingerprint rule matches type or message, not %q", k)
		}
		r.match[k] = glob(v)
	}
	switch {
	case len(r.match) == 0:
		return Rule{}, fmt.Errorf("a rule needs at least one matcher")
	case action == "" && r.inApp == nil:
		return Rule{}, fmt.Errorf("a frame rule ends with +app or -app; a fingerprint rule has -> and a fingerprint")
	}
	return r, nil
}

func glob(s string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	for _, c := range s {
		switch c {
		case '*':
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}

func (r Rule) matches(values map[string]string) bool {
	for k, re := range r.match {
		if !re.MatchString(values[k]) {
			return false
		}
	}
	return true
}

// ApplyRules applies rules to an error before grouping: frame rules to
// every exception's and thread's frames, then the first fingerprint rule
// matching an exception, unless the error has a fingerprint already.
func ApplyRules(rules []Rule, e *Error) {
	mark := func(frames []Frame) {
		for i := range frames {
			f := &frames[i]
			for _, r := range rules {
				if r.inApp != nil && r.matches(map[string]string{"module": f.Module, "function": f.Function, "file": f.File}) {
					f.InApp = *r.inApp
				}
			}
		}
	}
	for i := range e.Exceptions {
		mark(e.Exceptions[i].Frames)
	}
	for i := range e.Threads {
		mark(e.Threads[i].Frames)
	}
	if len(e.Fingerprint) > 0 {
		return
	}
	for _, r := range rules {
		if r.fingerprint == nil {
			continue
		}
		for _, x := range e.Exceptions {
			if r.matches(map[string]string{"type": x.Type, "message": x.Message}) {
				e.Fingerprint = r.fingerprint
				return
			}
		}
	}
}
