package tenancy

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestCheckExplore(t *testing.T) {
	for _, c := range []struct {
		spec ExploreSpec
		want []queryTerm
	}{
		{ExploreSpec{Dataset: "errors", Measure: "count", GroupBy: "tag:flavor", Query: "level:fatal !release:4.2.0 issue:#7 flavor:beta timeout", Days: 14},
			[]queryTerm{{"level", "fatal", false}, {"app_version", "4.2.0", true}, {"issue", "7", false}, {"tag:flavor", "beta", false}, {"text", "%timeout%", false}}},
		{ExploreSpec{Dataset: "logs", Measure: "installations", GroupBy: "attr:tier", Query: "severity:error", Days: 1},
			[]queryTerm{{"severity", "error", false}}},
		{ExploreSpec{Dataset: "spans", Measure: "p95", GroupBy: "http.host", Query: `op:http.client http.status_code:504 "checkout"`, Days: 90},
			[]queryTerm{{"op", "http.client", false}, {"http.status_code", "504", false}, {"text", "%checkout%", false}}},
		{ExploreSpec{Dataset: "sessions", Measure: "crash_free", GroupBy: "release", Query: "!status:started", Days: 8},
			[]queryTerm{{"status", "started", true}}},
		{ExploreSpec{Dataset: "sessions", Measure: "count", Days: 1}, nil},
	} {
		got, err := checkExplore(c.spec)
		if err != nil {
			t.Fatalf("%+v: %v", c.spec, err)
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%+v = %+v, want %+v", c.spec, got, c.want)
		}
	}
}

func TestCheckExploreRefuses(t *testing.T) {
	for _, c := range []struct {
		spec ExploreSpec
		want string
	}{
		{ExploreSpec{Dataset: "profiles", Measure: "count", Days: 1}, "errors, logs, spans, metrics or sessions"},
		{ExploreSpec{Dataset: "errors", Measure: "p95", Days: 1}, "errors can show count, installations"},
		{ExploreSpec{Dataset: "sessions", Measure: "count", Days: 9}, "1 to 8 days"},
		{ExploreSpec{Dataset: "errors", Measure: "count", Days: 0}, "1 to 90 days"},
		{ExploreSpec{Dataset: "spans", Measure: "count", GroupBy: "tag:x", Days: 1}, "spans group by op"},
		{ExploreSpec{Dataset: "errors", Measure: "count", GroupBy: "attr:x", Days: 1}, "errors group by"},
		{ExploreSpec{Dataset: "spans", Measure: "count", Query: "user:me", Days: 1}, "spans filter by"},
		{ExploreSpec{Dataset: "spans", Measure: "count", Query: "op:db", Days: 1}, "in op:db, use ui.load"},
		{ExploreSpec{Dataset: "sessions", Measure: "count", Query: "crash", Days: 1}, "take no free text"},
		{ExploreSpec{Dataset: "logs", Measure: "count", Query: "severity:fatal", Days: 1}, "in severity:fatal"},
		{ExploreSpec{Dataset: "errors", Measure: "count", Query: strings.Repeat("a ", 21), Days: 1}, "at most 20 terms"},
	} {
		_, err := checkExplore(c.spec)
		if !errors.Is(err, ErrInvalidArgument) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v, want %q", c.spec, err, c.want)
		}
	}
}
