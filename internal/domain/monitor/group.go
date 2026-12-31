package monitor

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"unicode/utf8"
)

// GroupingVersion is the grouping rules' version (monitor-v1 "Grouping").
const GroupingVersion = 1

// Hashes are an error's three grouping hashes. System is "" when no frame is symbolicated.
type Hashes struct {
	App, System, Value string
	// Symbolicated says a frame of the chosen exception has real names.
	Symbolicated bool
	// AppLines, SystemLines and ValueLines are what each hash was computed from, for the issue page.
	AppLines, SystemLines, ValueLines []string
}

// Grouping says how an error joined its issue, kept on the stored event for
// the issue page: the hash that matched (app, system or value; app for a new
// issue) and each hash with the lines it was computed from.
type Grouping struct {
	Version int           `json:"version"`
	Used    string        `json:"used"`
	Hashes  []GroupingKey `json:"hashes"`
}

// GroupingKey is one grouping hash and its input lines.
type GroupingKey struct {
	Kind  string   `json:"kind"`
	Hash  string   `json:"hash"`
	Lines []string `json:"lines"`
}

// Explain describes how h joined an issue, given what its hashes pointed at before.
func Explain(h Hashes, found map[string]IssueRef) *Grouping {
	used := "app"
	switch _, app := found[h.App]; {
	case app:
	case h.System != "" && found[h.System].Issue != "":
		used = "system"
	case found[h.Value].Issue != "" && h.Symbolicated && found[h.Value].Unsymbolicated:
		used = "value"
	}
	g := &Grouping{Version: 1, Used: used, Hashes: []GroupingKey{{Kind: "app", Hash: h.App, Lines: h.AppLines}}}
	if h.System != "" {
		g.Hashes = append(g.Hashes, GroupingKey{Kind: "system", Hash: h.System, Lines: h.SystemLines})
	}
	g.Hashes = append(g.Hashes, GroupingKey{Kind: "value", Hash: h.Value, Lines: h.ValueLines})
	return g
}

// Unsymbolicated says the error groups by its value only, so a later
// symbolicated error may claim its issue (rule 3).
func (h Hashes) Unsymbolicated() bool { return h.App == h.Value }

// anonymous rewrites generated names of anonymous functions, closures and
// lambdas to <anonymous>, per language. The vectors list the same patterns.
var anonymous = map[string][]*regexp.Regexp{
	"javascript": {regexp.MustCompile(`^(?:anonymous|<anonymous>|\?anon_\d+_.*)$`)},
	"dart":       {regexp.MustCompile(`<anonymous closure>|<fn>`)},
	"jvm":        {regexp.MustCompile(`lambda\$[A-Za-z0-9_]+\$\d+|\$lambda[$-]\d+|\$\d+`)},
}

// wrappers are the platforms' entry and lifecycle frames, removed before
// hashing: a JavaScript frame by function, a Dart frame by file prefix, a JVM
// frame by module and function. The vectors list the same entries.
var wrappers = map[string][]string{
	"javascript": {"__callFunction", "__guard", "__guardSafe", "callFunctionReturnFlushedQueue", "invokeCallbackAndReturnFlushedQueue", "flushedQueue"},
	"dart":       {"dart:async/", "dart:isolate-patch/", "dart:async-patch/"},
	"jvm": {"android.os.Handler.dispatchMessage", "android.os.Handler.handleCallback", "android.os.Looper.loop", "android.os.Looper.loopOnce",
		"android.app.ActivityThread.main", "java.lang.reflect.Method.invoke", "com.android.internal.os.RuntimeInit$MethodAndArgsCaller.run",
		"com.android.internal.os.ZygoteInit.main", "java.lang.Thread.run"},
}

var hermesBundle = regexp.MustCompile(`(?:\.bundle|\.jsbundle|\.hbc)$`)

// symbolicated says a frame names real code: a function name that isn't an
// address-only native frame or a Hermes release frame awaiting its map.
func symbolicated(lang string, f Frame) bool {
	if f.Function == "" {
		return false
	}
	return lang != "javascript" || !(f.Line <= 1 && hermesBundle.MatchString(f.File))
}

func wrapper(lang string, f Frame) bool {
	for _, w := range wrappers[lang] {
		switch lang {
		case "dart":
			if strings.HasPrefix(f.File, w) {
				return true
			}
		case "jvm":
			if f.Module+"."+f.Function == w {
				return true
			}
		default:
			if f.Function == w {
				return true
			}
		}
	}
	return false
}

func anon(lang, s string) string {
	for _, re := range anonymous[lang] {
		if lang == "javascript" {
			if re.MatchString(s) {
				return "<anonymous>"
			}
			continue
		}
		s = re.ReplaceAllString(s, "<anonymous>")
	}
	return s
}

// cleanFrames anonymizes names, drops a frame identical to the one before it
// and drops wrapper frames.
func cleanFrames(lang string, in []Frame) []Frame {
	var out []Frame
	for _, f := range in {
		f.Function, f.Module = anon(lang, f.Function), anon(lang, f.Module)
		if wrapper(lang, f) {
			continue
		}
		if n := len(out); n > 0 {
			p := out[n-1]
			if p.Function == f.Function && p.Module == f.Module && p.File == f.File && p.Line == f.Line && p.Column == f.Column && p.Address == f.Address {
				continue
			}
		}
		out = append(out, f)
	}
	return out
}

// chosen is the exception grouping uses: the last with an in-app frame, else
// the last with any frame, else the first; frameless errors with threads use
// the failing thread's frames.
func chosen(e *Error) Exception {
	if len(e.Exceptions) == 0 {
		return Exception{}
	}
	for i := len(e.Exceptions) - 1; i >= 0; i-- {
		for _, f := range e.Exceptions[i].Frames {
			if f.InApp {
				return e.Exceptions[i]
			}
		}
	}
	for i := len(e.Exceptions) - 1; i >= 0; i-- {
		if len(e.Exceptions[i].Frames) > 0 {
			return e.Exceptions[i]
		}
	}
	x := e.Exceptions[0]
	for _, t := range e.Threads {
		if t.Failing {
			x.Frames, x.Language = t.Frames, t.Language
			break
		}
	}
	return x
}

func digest(lines []string) string {
	h := sha256.New()
	h.Write([]byte("monitor-v1\n"))
	for _, l := range lines {
		h.Write([]byte(l + "\n"))
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}

func stackLines(typ string, frames []Frame) []string {
	lines := []string{"stack", typ}
	for _, f := range frames {
		name := f.Function
		if name == "" {
			name = f.File
		}
		lines = append(lines, f.Module+"\t"+name)
	}
	return lines
}

// Group computes an error's grouping hashes (monitor-v1 "Grouping").
func Group(e *Error) Hashes {
	x := chosen(e)
	var all, inApp []Frame
	for _, f := range cleanFrames(x.Language, x.Frames) {
		if symbolicated(x.Language, f) {
			all = append(all, f)
			if f.InApp {
				inApp = append(inApp, f)
			}
		}
	}
	valueLines := []string{"value", x.Type, NormalizeMessage(x.Message)}
	h := Hashes{Value: digest(valueLines), ValueLines: valueLines, Symbolicated: len(all) > 0}
	def, defLines := h.Value, valueLines
	switch {
	case len(inApp) > 0:
		defLines = stackLines(x.Type, inApp)
	case len(all) > 0:
		defLines = stackLines(x.Type, all)
	}
	if len(all) > 0 {
		def = digest(defLines)
		h.SystemLines = stackLines(x.Type, all)
		h.System = digest(h.SystemLines)
	}
	h.App, h.AppLines = def, defLines
	if len(e.Fingerprint) > 0 {
		lines := []string{"custom"}
		for _, p := range e.Fingerprint {
			lines = append(lines, strings.ReplaceAll(p, "{{default}}", def))
		}
		h.App, h.AppLines = digest(lines), lines
	}
	return h
}

// normalizers run in order over a message (monitor-v1 "Grouping").
var normalizers = []struct {
	re *regexp.Regexp
	to string
}{
	{regexp.MustCompile(`\[(?:redacted|email|card)\]|[A-Za-z0-9._%+-]{1,64}@[A-Za-z0-9.-]{1,253}\.[A-Za-z]{2,24}`), "<v>"},
	{regexp.MustCompile(`https?://[^\s"'<>]+`), "<url>"},
	{regexp.MustCompile(`\b[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}\b`), "<uuid>"},
	{regexp.MustCompile(`\b(?:[0-9a-fA-F]{64}|[0-9a-fA-F]{40}|[0-9a-fA-F]{32})\b`), "<hash>"},
	{regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}(?:[T ]\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?(?:Z|[+-]\d{2}:?\d{2})?)?`), "<date>"},
	{regexp.MustCompile(`\b\d{1,3}(?:\.\d{1,3}){3}\b|\b(?:[0-9a-fA-F]{0,4}:){2,7}[0-9a-fA-F]{1,4}\b`), "<ip>"},
	{regexp.MustCompile(`\b0x[0-9a-fA-F]+\b`), "<hex>"},
	{regexp.MustCompile(`\d+(?:\.\d+)?`), "<n>"},
	{regexp.MustCompile(`(^|[^A-Za-z0-9])(?:'[^']*'|"[^"]*")`), "$1<s>"},
	{regexp.MustCompile(`\s+`), " "},
}

// NormalizeMessage makes messages that differ only in values group together.
func NormalizeMessage(m string) string {
	for _, n := range normalizers {
		m = n.re.ReplaceAllString(m, n.to)
	}
	m = strings.TrimSpace(m)
	for len(m) > 512 {
		_, size := utf8.DecodeLastRuneInString(m)
		m = m[:len(m)-size]
	}
	return m
}

// IssueRef is what one stored hash points at.
type IssueRef struct {
	Issue          string
	Unsymbolicated bool
}

// Join decides the issue for an error from what its hashes point at
// (monitor-v1 "Joining an issue"): the issue, or "" for a new one, and
// whether the joined issue loses its unsymbolicated mark.
func Join(h Hashes, found map[string]IssueRef) (issue string, clearMark bool) {
	if r, ok := found[h.App]; ok {
		return r.Issue, false
	}
	if r, ok := found[h.System]; ok && h.System != "" {
		return r.Issue, false
	}
	if r, ok := found[h.Value]; ok && h.Symbolicated && r.Unsymbolicated {
		return r.Issue, true
	}
	return "", false
}

// Summary is how an issue is shown: the grouped exception's type, message
// and language, and its culprit, the top in-app frame (else the top frame)
// as "function (file)".
func Summary(e *Error) (typ, message, language, culprit string) {
	x := chosen(e)
	frames := cleanFrames(x.Language, x.Frames)
	var top *Frame
	for i := range frames {
		if frames[i].InApp {
			top = &frames[i]
			break
		}
	}
	if top == nil && len(frames) > 0 {
		top = &frames[0]
	}
	if top != nil {
		culprit = top.Function
		if top.File != "" {
			culprit = strings.TrimSpace(culprit + " (" + top.File + ")")
		}
	}
	return x.Type, x.Message, x.Language, culprit
}
