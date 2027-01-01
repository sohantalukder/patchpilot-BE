package tenancy

import (
	"encoding/json/v2"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/platform/paging"
)

// The Issues query language (ADR-0043): space-separated terms, each
// "key:value" or free text, either quoted with double quotes, "!" in front
// to negate. Terms all have to hold. Free words join into one phrase.
const (
	maxQueryLen   = 500
	maxQueryTerms = 20
)

// queryTerm is one condition of a query: a field of the row, or for an event
// key, the value on one of an issue's kept events in the period.
type queryTerm struct {
	Field string `json:"field"`
	Value string `json:"value"`
	Not   bool   `json:"negated"`
}

// issueQuery is a parsed query, split by where each term is checked.
type issueQuery struct {
	Issue, Event []queryTerm
}

var (
	queryKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,63}$`)
	numberPattern   = regexp.MustCompile(`^#[0-9]{1,9}$`)
	// eventKeys maps each key checked on kept events to its column: the
	// built-in dimensions ListIssueTags breaks down; any other key is a custom tag.
	eventKeys = map[string]string{
		"release": "app_version", "app_version": "app_version",
		"build": "app_build", "app_build": "app_build",
		"channel": "channel", "environment": "channel",
		"device": "device", "device.model": "device",
		"os": "os_version", "os.version": "os_version", "os_version": "os_version",
	}
	isValues = map[string]queryTerm{
		"unresolved": {Field: "state", Value: "unresolved"}, "resolved": {Field: "state", Value: "resolved"},
		"ignored": {Field: "state", Value: "ignored"}, "archived": {Field: "state", Value: "ignored"},
		"new": {Field: "substatus", Value: "new"}, "ongoing": {Field: "substatus", Value: "ongoing"},
		"escalating": {Field: "substatus", Value: "escalating"}, "regressed": {Field: "substatus", Value: "regressed"},
		"for_review": {Field: "for_review"}, "reviewed": {Field: "for_review", Not: true},
		"bookmarked": {Field: "bookmarked"},
		"unhandled":  {Field: "level", Value: "fatal"}, "handled": {Field: "level", Value: "error"},
		"assigned": {Field: "assigned", Value: "none", Not: true}, "unassigned": {Field: "assigned", Value: "none"},
	}
)

// parseIssueQuery parses an Issues query, refusing what it can't apply with
// a message naming the term.
func parseIssueQuery(query string) (issueQuery, error) {
	var out issueQuery
	if !utf8.ValidString(query) || utf8.RuneCountInString(query) > maxQueryLen {
		return out, fmt.Errorf("%w: a query is at most %d characters", ErrInvalidArgument, maxQueryLen)
	}
	tokens, err := queryTokens(query)
	if err != nil {
		return out, err
	}
	if len(tokens) > maxQueryTerms {
		return out, fmt.Errorf("%w: a query has at most %d terms", ErrInvalidArgument, maxQueryTerms)
	}
	var words []string
	for _, t := range tokens {
		if t.key == "" {
			if !t.quoted && !t.not && !numberPattern.MatchString(t.value) {
				words = append(words, t.value)
				continue
			}
			term, err := textTerm(t.value, t.not)
			if err != nil {
				return out, err
			}
			out.Issue = append(out.Issue, term)
			continue
		}
		if err := out.add(t); err != nil {
			return out, err
		}
	}
	if len(words) > 0 {
		term, err := textTerm(strings.Join(words, " "), false)
		if err != nil {
			return out, err
		}
		out.Issue = append(out.Issue, term)
	}
	return out, nil
}

// textTerm matches type, message or culprit, or "#12" an issue number.
func textTerm(text string, not bool) (queryTerm, error) {
	if numberPattern.MatchString(text) {
		return queryTerm{Field: "number", Value: text[1:], Not: not}, nil
	}
	p, err := paging.Pattern(text)
	if err != nil || p == "" {
		return queryTerm{}, fmt.Errorf("%w: search text is 1 to %d characters", ErrInvalidArgument, paging.MaxSearch)
	}
	return queryTerm{Field: "text", Value: p, Not: not}, nil
}

func (q *issueQuery) add(t queryToken) error {
	bad := func(want string) error {
		return fmt.Errorf("%w: in %s:%s, %s", ErrInvalidArgument, t.key, t.value, want)
	}
	if t.value == "" {
		return bad("add a value after the colon")
	}
	issue := func(field string, allowed ...string) error {
		if len(allowed) > 0 && !slices.Contains(allowed, t.value) {
			return bad("use " + strings.Join(allowed, ", "))
		}
		q.Issue = append(q.Issue, queryTerm{Field: field, Value: t.value, Not: t.not})
		return nil
	}
	switch t.key {
	case "is":
		term, ok := isValues[t.value]
		if !ok {
			return bad("use unresolved, resolved, ignored, new, ongoing, escalating, regressed, for_review, reviewed, bookmarked, unhandled, handled, assigned or unassigned")
		}
		term.Not = term.Not != t.not
		q.Issue = append(q.Issue, term)
		return nil
	case "assigned", "assigned_to":
		if t.value != "me" && t.value != "none" && uuid.Validate(t.value) != nil && (!strings.Contains(t.value, "@") || len(t.value) > 254) {
			return bad("use me, none or a member's email")
		}
		t.value = strings.ToLower(t.value)
		return issue("assigned")
	case "priority":
		return issue("priority", issuePriorities...)
	case "level":
		return issue("level", "fatal", "error")
	case "platform":
		return issue("platform", "android", "ios")
	case "type", "message", "culprit":
		p, err := paging.Pattern(t.value)
		if err != nil {
			return bad(fmt.Sprintf("at most %d characters", paging.MaxSearch))
		}
		q.Issue = append(q.Issue, queryTerm{Field: t.key, Value: p, Not: t.not})
		return nil
	}
	if utf8.RuneCountInString(t.value) > 200 {
		return bad("at most 200 characters")
	}
	field, ok := eventKeys[t.key]
	if !ok {
		field = "tag:" + t.key
	}
	q.Event = append(q.Event, queryTerm{Field: field, Value: t.value, Not: t.not})
	return nil
}

type queryToken struct {
	key, value  string
	not, quoted bool
}

// queryTokens splits a query into terms. A quote runs to the next unescaped
// quote (\" and \\ inside); a key is what comes before the first colon of an
// unquoted start, when it looks like one.
func queryTokens(query string) ([]queryToken, error) {
	var out []queryToken
	rs := []rune(query)
	for i := 0; i < len(rs); {
		if rs[i] == ' ' || rs[i] == '\t' || rs[i] == '\n' {
			i++
			continue
		}
		var t queryToken
		if rs[i] == '!' {
			t.not = true
			i++
		}
		var b strings.Builder
		inQuote, sawColon := false, false
		for ; i < len(rs); i++ {
			r := rs[i]
			switch {
			case inQuote && r == '\\' && i+1 < len(rs) && (rs[i+1] == '"' || rs[i+1] == '\\'):
				i++
				b.WriteRune(rs[i])
			case r == '"':
				inQuote = !inQuote
				t.quoted = true
			case !inQuote && (r == ' ' || r == '\t' || r == '\n'):
				goto done
			case !inQuote && r == ':' && !sawColon && !t.quoted && queryKeyPattern.MatchString(b.String()):
				sawColon = true
				t.key = b.String()
				b.Reset()
				t.quoted = false
			default:
				b.WriteRune(r)
			}
		}
	done:
		if inQuote {
			return nil, fmt.Errorf("%w: a quote is not closed", ErrInvalidArgument)
		}
		t.value = b.String()
		if t.key == "" && t.value == "" {
			if t.not {
				return nil, fmt.Errorf("%w: ! needs a term after it", ErrInvalidArgument)
			}
			continue
		}
		out = append(out, t)
	}
	return out, nil
}

// filterQuery is the filter's query and its older fields as one query.
func filterQuery(f IssueFilter) (issueQuery, error) {
	if (f.State != "" && !slices.Contains(issueStates, f.State)) || (f.Platform != "" && f.Platform != "android" && f.Platform != "ios") ||
		(f.Priority != "" && !slices.Contains(issuePriorities, f.Priority)) || (f.Substatus != "" && !slices.Contains(issueSubstatuses, f.Substatus)) ||
		(f.Assignee != "" && f.Assignee != "none" && f.Assignee != "me" && uuid.Validate(f.Assignee) != nil) || !slices.Contains(issueSorts, f.Sort) || len(f.AppVersion) > 64 {
		return issueQuery{}, fmt.Errorf("%w: unknown state, platform, priority, substatus, assignee or sort", ErrInvalidArgument)
	}
	q, err := parseIssueQuery(f.Query)
	if err != nil {
		return q, err
	}
	for _, t := range []queryTerm{{"state", f.State, false}, {"platform", f.Platform, false}, {"priority", f.Priority, false},
		{"substatus", f.Substatus, false}, {"assigned", f.Assignee, false}} {
		if t.Value != "" {
			q.Issue = append(q.Issue, t)
		}
	}
	if f.BookmarkedOnly {
		q.Issue = append(q.Issue, queryTerm{Field: "bookmarked"})
	}
	if f.AppVersion != "" {
		q.Event = append(q.Event, queryTerm{Field: "app_version", Value: f.AppVersion})
	}
	if search := strings.TrimSpace(f.Search); search != "" {
		term, err := textTerm(search, false)
		if err != nil {
			return q, fmt.Errorf("%w: search is at most %d characters", ErrInvalidArgument, paging.MaxSearch)
		}
		q.Issue = append(q.Issue, term)
	}
	return q, nil
}

// termsJSON is terms as the query takes them.
func termsJSON(terms []queryTerm) []byte {
	if terms == nil {
		terms = []queryTerm{}
	}
	b, _ := json.Marshal(terms)
	return b
}
