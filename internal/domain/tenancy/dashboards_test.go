package tenancy

import (
	"errors"
	"strings"
	"testing"
)

func TestDashboardTemplatesAreValid(t *testing.T) {
	for id, tmpl := range dashboardTemplates {
		if _, _, err := checkDashboard(tmpl.name, 90, tmpl.widgets); err != nil {
			t.Errorf("template %s: %v", id, err)
		}
	}
}

func TestCheckDashboard(t *testing.T) {
	w := func(id string) Widget {
		return Widget{ID: id, Title: "Errors", Kind: "number", Width: 1, Dataset: "errors", Measure: "count"}
	}
	name, raw, err := checkDashboard("  Release health ", 30, []Widget{w("a"), {ID: "b", Title: " Sessions ", Kind: "line", Width: 4, Dataset: "sessions", Measure: "crash_free", GroupBy: "release"}})
	if err != nil || name != "Release health" || !strings.Contains(string(raw), `"title":"Sessions"`) {
		t.Fatalf("a good dashboard = %q %s %v", name, raw, err)
	}
	if _, raw, _ := checkDashboard("Empty", 7, nil); string(raw) != "[]" {
		t.Fatalf("no widgets = %s", raw)
	}
	many := make([]Widget, 25)
	for i := range many {
		many[i] = w(string(rune('a'+i%26)) + "x")
	}
	for name, c := range map[string]struct {
		name    string
		days    int
		widgets []Widget
		want    string
	}{
		"no name":            {"", 7, nil, "a name is 1 to 64"},
		"a long period":      {"D", 91, nil, "1 to 90 days"},
		"too many":           {"D", 7, many, "at most 24 widgets"},
		"a repeated ID":      {"D", 7, []Widget{w("a"), w("a")}, "widget 2: needs its own ID"},
		"an odd kind":        {"D", 7, []Widget{{ID: "a", Title: "T", Kind: "pie", Width: 1, Dataset: "errors", Measure: "count"}}, "number, line, bar or table"},
		"an odd width":       {"D", 7, []Widget{{ID: "a", Title: "T", Kind: "bar", Width: 3, Dataset: "errors", Measure: "count"}}, "1, 2 or 4"},
		"a bad query":        {"D", 7, []Widget{{ID: "a", Title: "T", Kind: "bar", Width: 1, Dataset: "spans", Measure: "count", Query: "op:db"}}, "widget 1: in op:db"},
		"a missing title":    {"D", 7, []Widget{{ID: "a", Kind: "bar", Width: 1, Dataset: "errors", Measure: "count"}}, "a title is 1 to 64"},
		"an unknown dataset": {"D", 7, []Widget{{ID: "a", Title: "T", Kind: "bar", Width: 1, Dataset: "profiles", Measure: "count"}}, "errors, logs, spans, metrics or sessions"},
	} {
		_, _, err := checkDashboard(c.name, c.days, c.widgets)
		if !errors.Is(err, ErrInvalidArgument) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	if _, _, err := checkDashboard("Sessions", 90, []Widget{{ID: "a", Title: "T", Kind: "number", Width: 1, Dataset: "sessions", Measure: "count"}}); err != nil {
		t.Errorf("a 90-day dashboard with a sessions widget (capped to 8 days) was refused: %v", err)
	}
}
