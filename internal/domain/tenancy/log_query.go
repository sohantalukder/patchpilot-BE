package tenancy

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/platform/paging"
)

var (
	logSeverities = []string{"debug", "info", "warning", "error"}
	// logKeys maps each Logs query key to the column it reads; any other key is an attribute.
	logKeys = map[string]string{
		"severity": "severity", "level": "severity", "logger": "logger",
		"release": "app_version", "app_version": "app_version", "build": "app_build", "app_build": "app_build",
		"channel": "channel", "environment": "channel", "device": "device", "device.model": "device",
		"os": "os_version", "os.version": "os_version", "os_version": "os_version",
		"platform": "platform", "screen": "screen", "session": "session", "installation": "installation",
	}
)

// parseLogQuery parses a Logs query (ADR-0044): the Issues query's syntax
// with the keys of a log record; free words match the message.
func parseLogQuery(query string) ([]queryTerm, error) {
	if !utf8.ValidString(query) || utf8.RuneCountInString(query) > maxQueryLen {
		return nil, fmt.Errorf("%w: a query is at most %d characters", ErrInvalidArgument, maxQueryLen)
	}
	tokens, err := queryTokens(query)
	if err != nil {
		return nil, err
	}
	if len(tokens) > maxQueryTerms {
		return nil, fmt.Errorf("%w: a query has at most %d terms", ErrInvalidArgument, maxQueryTerms)
	}
	var out []queryTerm
	var words []string
	text := func(v string, not bool) error {
		p, err := paging.Pattern(v)
		if err != nil || p == "" {
			return fmt.Errorf("%w: search text is 1 to %d characters", ErrInvalidArgument, paging.MaxSearch)
		}
		out = append(out, queryTerm{Field: "text", Value: p, Not: not})
		return nil
	}
	for _, t := range tokens {
		if t.key == "" {
			if !t.quoted && !t.not {
				words = append(words, t.value)
			} else if err := text(t.value, t.not); err != nil {
				return nil, err
			}
			continue
		}
		bad := func(want string) error {
			return fmt.Errorf("%w: in %s:%s, %s", ErrInvalidArgument, t.key, t.value, want)
		}
		field, known := logKeys[t.key]
		switch {
		case t.value == "":
			return nil, bad("add a value after the colon")
		case utf8.RuneCountInString(t.value) > 200:
			return nil, bad("at most 200 characters")
		case field == "severity" && !slices.Contains(logSeverities, t.value):
			return nil, bad("use debug, info, warning or error")
		case field == "platform" && t.value != "android" && t.value != "ios":
			return nil, bad("use android or ios")
		case field == "session" && uuid.Validate(t.value) != nil:
			return nil, bad("use a session ID")
		case field == "installation" && (len(t.value) != 16 || !shortIDPattern.MatchString(strings.ToLower(t.value))):
			return nil, bad("use a 16-character short ID")
		case field == "installation":
			t.value = strings.ToLower(t.value)
		case field == "session":
			t.value = strings.ToLower(t.value)
		case !known:
			field = "attr:" + t.key
		}
		out = append(out, queryTerm{Field: field, Value: t.value, Not: t.not})
	}
	if len(words) > 0 {
		if err := text(strings.Join(words, " "), false); err != nil {
			return nil, err
		}
	}
	return out, nil
}
