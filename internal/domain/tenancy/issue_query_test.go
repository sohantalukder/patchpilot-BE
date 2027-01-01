package tenancy

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestParseIssueQuery(t *testing.T) {
	for _, c := range []struct {
		query        string
		issue, event []issueTerm
	}{
		{query: ""},
		{query: "is:unresolved !priority:low", issue: []issueTerm{{"state", "unresolved", false}, {"priority", "low", true}}},
		{query: "is:archived is:reviewed !is:unassigned", issue: []issueTerm{{"state", "ignored", false}, {"for_review", "", true}, {"assigned", "none", true}}},
		{query: "is:unhandled level:error assigned:Dev@Example.com", issue: []issueTerm{{"level", "fatal", false}, {"level", "error", false}, {"assigned", "dev@example.com", false}}},
		{query: `release:4.2.0 device:"Pixel 8" !os:15 flavor:beta`,
			event: []issueTerm{{"app_version", "4.2.0", false}, {"device", "Pixel 8", false}, {"os_version", "15", true}, {"tag:flavor", "beta", false}}},
		{query: "no element #12 cart", issue: []issueTerm{{"number", "12", false}, {"text", "%no element cart%", false}}},
		{query: `"50%_off" !timeout type:State`, issue: []issueTerm{{"text", `%50\%\_off%`, false}, {"text", "%timeout%", true}, {"type", "%State%", false}}},
		{query: `message:"say \"hi\""`, issue: []issueTerm{{"message", `%say "hi"%`, false}}},
		{query: `"http://x.io/a:b"`, issue: []issueTerm{{"text", "%http://x.io/a:b%", false}}},
	} {
		got, err := parseIssueQuery(c.query)
		if err != nil {
			t.Fatalf("%q: %v", c.query, err)
		}
		if !reflect.DeepEqual(got.Issue, c.issue) || !reflect.DeepEqual(got.Event, c.event) {
			t.Errorf("%q = %+v %+v, want %+v %+v", c.query, got.Issue, got.Event, c.issue, c.event)
		}
	}
}

func TestParseIssueQueryRefuses(t *testing.T) {
	for query, want := range map[string]string{
		"is:open":                         "in is:open, use unresolved",
		"priority:urgent":                 "priority:urgent",
		"level:warning":                   "level:warning",
		"assigned:bob":                    "assigned:bob",
		"release:":                        "in release:, add a value",
		`device:"Pixel 8`:                 "quote is not closed",
		"!":                               "! needs a term",
		strings.Repeat("a ", 21):          "at most 20 terms",
		strings.Repeat("x", 501):          "at most 500 characters",
		"tag:" + strings.Repeat("v", 201): "at most 200 characters",
	} {
		_, err := parseIssueQuery(query)
		if !errors.Is(err, ErrInvalidArgument) || !strings.Contains(err.Error(), want) {
			t.Errorf("%.40q: %v, want %q", query, err, want)
		}
	}
}

func TestFilterQueryKeepsOlderFields(t *testing.T) {
	got, err := filterQuery(IssueFilter{State: "unresolved", AppVersion: "4.2.0", Search: "#7", BookmarkedOnly: true, Query: "platform:ios"})
	if err != nil {
		t.Fatal(err)
	}
	wantIssue := []issueTerm{{"platform", "ios", false}, {"state", "unresolved", false}, {"bookmarked", "", false}, {"number", "7", false}}
	if !reflect.DeepEqual(got.Issue, wantIssue) || !reflect.DeepEqual(got.Event, []issueTerm{{"app_version", "4.2.0", false}}) {
		t.Fatalf("got %+v %+v", got.Issue, got.Event)
	}
	if string(termsJSON(nil)) != "[]" || string(termsJSON(got.Event)) != `[{"field":"app_version","value":"4.2.0","negated":false}]` {
		t.Fatalf("terms JSON = %s %s", termsJSON(nil), termsJSON(got.Event))
	}
}
