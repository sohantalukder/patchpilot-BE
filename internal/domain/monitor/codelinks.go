package monitor

import (
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Code links (ADR-0052): text settings, one rule a line, blank lines and
// lines starting with # skipped, like grouping and scrubbing rules.
const (
	MaxCodeText    = 4096
	MaxTrackerText = 1024
	maxMappings    = 20
	maxOwnerRules  = 50
	maxTrackers    = 3
	MaxCommits     = 500
	maxCommitFiles = 100
	maxSuspects    = 5
)

// settingLine is a line of a text setting that holds a rule, with its 1-based number.
type settingLine struct {
	n    int
	text string
}

// settingLines returns the lines of a text setting that hold a rule, at most max.
func settingLines(text string, max int) ([]settingLine, error) {
	var out []settingLine
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if len(out) == max {
			return nil, fmt.Errorf("line %d: at most %d rules", i+1, max)
		}
		out = append(out, settingLine{i + 1, line})
	}
	return out, nil
}

// CodeMapping maps a stack path prefix to a place in a repository.
type CodeMapping struct {
	Prefix, Repo, Branch, Path string
}

// ParseCodeMappings reads `<prefix> => <https repository URL> <branch> [<path in the repository>]` lines.
func ParseCodeMappings(text string) ([]CodeMapping, error) {
	if len(text) > MaxCodeText {
		return nil, fmt.Errorf("code mappings are at most %d bytes", MaxCodeText)
	}
	lines, err := settingLines(text, maxMappings)
	if err != nil {
		return nil, err
	}
	out := make([]CodeMapping, 0, len(lines))
	for _, l := range lines {
		n, line := l.n, l.text
		prefix, rest, ok := strings.Cut(line, "=>")
		f := strings.Fields(rest)
		prefix = strings.TrimSpace(prefix)
		if !ok || prefix == "" || len(f) < 2 || len(f) > 3 {
			return nil, fmt.Errorf("line %d: write <stack path prefix> => <repository URL> <branch> [<path>]", n)
		}
		if !httpsURL(f[0]) {
			return nil, fmt.Errorf("line %d: the repository is an https URL", n)
		}
		m := CodeMapping{Prefix: prefix, Repo: strings.TrimSuffix(f[0], "/"), Branch: f[1], Path: prefix}
		if len(f) == 3 {
			m.Path = f[2]
		}
		out = append(out, m)
	}
	return out, nil
}

func httpsURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && len(s) <= 512
}

// RepoPath is where a frame's file is in the repository by the first mapping whose prefix it starts with.
func RepoPath(mappings []CodeMapping, file string) (string, bool) {
	for _, m := range mappings {
		if rest, ok := strings.CutPrefix(file, m.Prefix); ok {
			return m.Path + rest, true
		}
	}
	return "", false
}

// OwnerRule names a member for frames under a path or errors of a type.
type OwnerRule struct {
	Kind  string `json:"kind"`
	Glob  string `json:"glob"`
	Email string `json:"email,omitzero"`
	// Identity is the member the email named when the rules were saved.
	Identity string `json:"identity,omitzero"`
}

// ParseOwnership reads `path:<glob> <email>` and `type:<glob> <email>` lines.
func ParseOwnership(text string) ([]OwnerRule, error) {
	if len(text) > MaxCodeText {
		return nil, fmt.Errorf("ownership rules are at most %d bytes", MaxCodeText)
	}
	lines, err := settingLines(text, maxOwnerRules)
	if err != nil {
		return nil, err
	}
	out := make([]OwnerRule, 0, len(lines))
	for _, l := range lines {
		n, line := l.n, l.text
		f := strings.Fields(line)
		if len(f) != 2 {
			return nil, fmt.Errorf("line %d: write path:<glob> <email> or type:<glob> <email>", n)
		}
		kind, glob, ok := strings.Cut(f[0], ":")
		if !ok || (kind != "path" && kind != "type") || glob == "" || len(glob) > 200 {
			return nil, fmt.Errorf("line %d: a rule starts with path: or type: and a pattern", n)
		}
		if a, err := mail.ParseAddress(f[1]); err != nil || a.Address != f[1] {
			return nil, fmt.Errorf("line %d: %q is not an email address", n, f[1])
		}
		out = append(out, OwnerRule{Kind: kind, Glob: glob, Email: strings.ToLower(f[1])})
	}
	return out, nil
}

// globRE turns a path glob into an expression: ** any run, * any run without /, ? one character.
func globRE(glob string, path bool) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(glob); i++ {
		switch {
		case strings.HasPrefix(glob[i:], "**"):
			b.WriteString(".*")
			i++
		case glob[i] == '*' && path:
			b.WriteString("[^/]*")
		case glob[i] == '*':
			b.WriteString(".*")
		case glob[i] == '?':
			b.WriteString(".")
		default:
			b.WriteString(regexp.QuoteMeta(glob[i : i+1]))
		}
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}

// Owner is the last rule that matches the top in-app frame's file (a Dart package: file as lib/) or the exception type;
// -1 when none does.
func Owner(rules []OwnerRule, file, typ string) int {
	found := -1
	for i, r := range rules {
		if (r.Kind == "path" && file != "" && globRE(r.Glob, true).MatchString(sourcePath(file))) || (r.Kind == "type" && typ != "" && globRE(r.Glob, false).MatchString(typ)) {
			found = i
		}
	}
	return found
}

// TopAppFile is the file of the first in-app frame of an error's first exception, "" when none has one.
func TopAppFile(e *Error) string {
	if len(e.Exceptions) == 0 {
		return ""
	}
	for _, f := range e.Exceptions[0].Frames {
		if f.InApp && f.File != "" {
			return f.File
		}
	}
	return ""
}

// Tracker is a place new issues for this app can be created with a prefilled link.
type Tracker struct {
	Kind, URL, ProjectID, IssueTypeID string
}

var digits = regexp.MustCompile(`^[0-9]{1,18}$`)

// ParseTrackers reads `github <URL>`, `gitlab <URL>` and `jira <site URL> <project ID> <issue type ID>` lines.
func ParseTrackers(text string) ([]Tracker, error) {
	if len(text) > MaxTrackerText {
		return nil, fmt.Errorf("trackers are at most %d bytes", MaxTrackerText)
	}
	lines, err := settingLines(text, maxTrackers)
	if err != nil {
		return nil, err
	}
	out := make([]Tracker, 0, len(lines))
	for _, l := range lines {
		n, f := l.n, strings.Fields(l.text)
		switch {
		case len(f) == 2 && (f[0] == "github" || f[0] == "gitlab") && httpsURL(f[1]):
			out = append(out, Tracker{Kind: f[0], URL: strings.TrimSuffix(f[1], "/")})
		case len(f) == 4 && f[0] == "jira" && httpsURL(f[1]) && digits.MatchString(f[2]) && digits.MatchString(f[3]):
			out = append(out, Tracker{Kind: "jira", URL: strings.TrimSuffix(f[1], "/"), ProjectID: f[2], IssueTypeID: f[3]})
		default:
			return nil, fmt.Errorf("line %d: write github <URL>, gitlab <URL> or jira <site URL> <project ID> <issue type ID>", n)
		}
	}
	return out, nil
}

// Commit is one commit of a release, as the CLI read it from git.
type Commit struct {
	SHA     string    `json:"sha"`
	Author  string    `json:"author"`
	Time    time.Time `json:"time"`
	Subject string    `json:"subject"`
	Files   []string  `json:"files"`
}

var shaPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

// CleanCommits checks a release's commits: at most 500, each a full SHA, an author name and subject cut to 128 and 256
// bytes, and at most 100 changed paths of at most 512 bytes.
func CleanCommits(in []Commit) ([]Commit, error) {
	if len(in) == 0 || len(in) > MaxCommits {
		return nil, fmt.Errorf("a release has 1 to %d commits", MaxCommits)
	}
	seen := map[string]bool{}
	out := make([]Commit, 0, len(in))
	for _, c := range in {
		if !shaPattern.MatchString(c.SHA) {
			return nil, errors.New("a commit SHA is 40 lowercase hexadecimal characters")
		}
		if seen[c.SHA] {
			continue
		}
		seen[c.SHA] = true
		if len(c.Files) > maxCommitFiles {
			c.Files = c.Files[:maxCommitFiles]
		}
		files := make([]string, 0, len(c.Files))
		for _, f := range c.Files {
			if f = clean(f, 512); f != "" {
				files = append(files, f)
			}
		}
		out = append(out, Commit{SHA: c.SHA, Author: clean(c.Author, 128), Time: c.Time.UTC(), Subject: clean(c.Subject, 256), Files: files})
	}
	return out, nil
}

// Suspect is a commit that changed a file in an error's stack, and the topmost frame it changed.
type Suspect struct {
	Commit Commit
	Frame  int
	File   string
}

// SuspectCommits ranks the commits that changed the in-app frame files by how high the frame is, newest first on
// ties, at most 5. A frame file is matched through the code mappings, or by path suffix when none fits.
func SuspectCommits(frameFiles []string, commits []Commit, mappings []CodeMapping) []Suspect {
	var out []Suspect
	for _, c := range commits {
		best := Suspect{Frame: -1}
		for i, f := range frameFiles {
			if best.Frame >= 0 || f == "" {
				break
			}
			rp, mapped := RepoPath(mappings, f)
			for _, p := range c.Files {
				if (mapped && p == rp) || (!mapped && sameFile(f, p)) {
					best = Suspect{Commit: c, Frame: i, File: p}
					break
				}
			}
		}
		if best.Frame >= 0 {
			out = append(out, best)
		}
	}
	slices.SortStableFunc(out, func(a, b Suspect) int {
		if a.Frame != b.Frame {
			return a.Frame - b.Frame
		}
		return b.Commit.Time.Compare(a.Commit.Time)
	})
	return out[:min(len(out), maxSuspects)]
}

// sourcePath is a frame's file as a path in its project: a Dart package:name/x.dart file is lib/x.dart.
func sourcePath(file string) string {
	if rest, ok := strings.CutPrefix(file, "package:"); ok {
		_, rest, _ = strings.Cut(rest, "/")
		return "lib/" + rest
	}
	return strings.TrimPrefix(file, "/")
}

// sameFile reports whether a frame's file and a repository path name the same file: one ends with the other at a /.
func sameFile(frame, repo string) bool {
	frame = sourcePath(frame)
	return frame == repo || strings.HasSuffix(repo, "/"+frame) || strings.HasSuffix(frame, "/"+repo)
}
