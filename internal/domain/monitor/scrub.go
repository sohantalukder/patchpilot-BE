package monitor

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"regexp"
	"strings"
)

// Scrubbing rules (ADR-0051 §8): one rule a line, applied by ingest to every
// record after the built-in redaction. Blank lines and lines starting with #
// are skipped.
//
//	text: card *
//	text: order-????-??
//	key: email
//
// A text rule replaces what its pattern matches (* any run, at the end the rest of the word; ? one character)
// in messages, log bodies, tag, attribute and extra values, step text and span
// descriptions with [filtered]. A key rule drops tags, attributes and extra
// members with that exact name.
const (
	maxScrubRules = 50
	MaxScrubText  = 4096
	filtered      = "[filtered]"
)

// ScrubRules are an app's parsed scrubbing rules; the zero value changes nothing.
type ScrubRules struct {
	texts []*regexp.Regexp
	keys  map[string]bool
}

// ParseScrubRules reads rules text; an error names the first line that doesn't parse.
func ParseScrubRules(text string) (ScrubRules, error) {
	var r ScrubRules
	if len(text) > MaxScrubText {
		return r, fmt.Errorf("scrubbing rules are at most %d bytes", MaxScrubText)
	}
	n := 0
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if n++; n > maxScrubRules {
			return r, fmt.Errorf("line %d: at most %d rules", i+1, maxScrubRules)
		}
		kind, value, ok := strings.Cut(line, ":")
		value = strings.TrimSpace(value)
		switch {
		case !ok || value == "" || len(value) > 200:
			return r, fmt.Errorf("line %d: write text: <pattern> or key: <name>", i+1)
		case strings.TrimSpace(kind) == "text":
			if strings.Trim(value, "*?") == "" {
				return r, fmt.Errorf("line %d: a pattern needs some text besides * and ?", i+1)
			}
			r.texts = append(r.texts, regexp.MustCompile(wildcard(value)))
		case strings.TrimSpace(kind) == "key":
			if r.keys == nil {
				r.keys = map[string]bool{}
			}
			r.keys[value] = true
		default:
			return r, fmt.Errorf("line %d: a rule is text: <pattern> or key: <name>", i+1)
		}
	}
	return r, nil
}

// wildcard turns a pattern into a case-insensitive expression: * the shortest run within a line, or at the end of the
// pattern the rest of the word; ? one character.
func wildcard(p string) string {
	var b strings.Builder
	b.WriteString("(?i)")
	for i, c := range p {
		switch {
		case c == '*' && i == len(p)-1:
			b.WriteString(`\S*`)
		case c == '*':
			b.WriteString(".*?")
		case c == '?':
			b.WriteString(".")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	return b.String()
}

// Empty reports whether the rules change nothing.
func (r ScrubRules) Empty() bool { return len(r.texts) == 0 && len(r.keys) == 0 }

// Text replaces what the text rules match in s.
func (r ScrubRules) Text(s string) string {
	for _, re := range r.texts {
		s = re.ReplaceAllLiteralString(s, filtered)
	}
	return s
}

// Drop reports whether a key rule names k.
func (r ScrubRules) Drop(k string) bool { return r.keys[k] }

// Error applies the rules to an error record in place.
func (r ScrubRules) Error(e *Error) {
	if r.Empty() {
		return
	}
	for i := range e.Exceptions {
		e.Exceptions[i].Message = r.Text(e.Exceptions[i].Message)
	}
	for k, v := range e.Tags {
		if r.Drop(k) {
			delete(e.Tags, k)
		} else {
			e.Tags[k] = r.Text(v)
		}
	}
	for k, v := range e.Extra {
		var s string
		switch {
		case r.Drop(k):
			delete(e.Extra, k)
		case v.Kind() == '"' && json.Unmarshal(v, &s) == nil:
			e.Extra[k], _ = json.Marshal(r.Text(s))
		}
	}
	for i, raw := range e.Steps {
		var m map[string]jsontext.Value
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		for _, k := range []string{"body", "target"} {
			var s string
			if v, ok := m[k]; ok && json.Unmarshal(v, &s) == nil {
				m[k], _ = json.Marshal(r.Text(s))
			}
		}
		if b, err := json.Marshal(m, json.Deterministic(true)); err == nil {
			e.Steps[i] = b
		}
	}
}

// Log applies the rules to a log record in place.
func (r ScrubRules) Log(l *Log) {
	if r.Empty() {
		return
	}
	l.Body = r.Text(l.Body)
	for k, v := range l.Attributes {
		if r.Drop(k) {
			delete(l.Attributes, k)
		} else if s, ok := v.(string); ok {
			l.Attributes[k] = r.Text(s)
		}
	}
}

// Span applies the rules to a span's description in place.
func (r ScrubRules) Span(s *Span) {
	if !r.Empty() {
		s.Description = r.Text(s.Description)
	}
}

// Metric applies the rules to a metric's tags in place.
func (r ScrubRules) Metric(m *Metric) {
	for k, v := range m.Tags {
		if r.Drop(k) {
			delete(m.Tags, k)
		} else {
			m.Tags[k] = r.Text(v)
		}
	}
}
