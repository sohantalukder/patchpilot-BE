package monitor

import (
	"encoding/json/v2"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"testing"
)

// groupingVectors is the "grouping" class of the monitor-v1 vectors. The
// expected values come from an implementation written separately from the
// spec, so this test compares two readings of it.
type groupingVectors struct {
	Grouping struct {
		Rules struct {
			Anonymous map[string][]string `json:"anonymous"`
			Wrappers  map[string][]string `json:"wrappers"`
		} `json:"rules"`
		Normalize []struct{ In, Out string } `json:"normalize"`
		Hashes    []struct {
			Name         string `json:"name"`
			Error        Error  `json:"error"`
			App          string `json:"app"`
			System       string `json:"system"`
			Value        string `json:"value"`
			Symbolicated bool   `json:"symbolicated"`
		} `json:"hashes"`
		Sequences []struct {
			Name           string  `json:"name"`
			Errors         []Error `json:"errors"`
			Issues         []int   `json:"issues"`
			Unsymbolicated []bool  `json:"unsymbolicated"`
		} `json:"sequences"`
	} `json:"grouping"`
}

func loadGrouping(t *testing.T) groupingVectors {
	t.Helper()
	b, err := os.ReadFile(vectorsFile)
	if err != nil {
		t.Fatal(err)
	}
	var v groupingVectors
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestGroupingRulesMatchVectors(t *testing.T) {
	v := loadGrouping(t).Grouping
	got := map[string][]string{}
	for lang, res := range anonymous {
		for _, re := range res {
			got[lang] = append(got[lang], re.String())
		}
	}
	if !reflect.DeepEqual(got, v.Rules.Anonymous) || !reflect.DeepEqual(wrappers, v.Rules.Wrappers) {
		t.Fatalf("grouping rules differ from the vectors:\nanonymous %v\nwrappers %v", got, wrappers)
	}
	for _, res := range v.Rules.Anonymous {
		for _, re := range res {
			regexp.MustCompile(re)
		}
	}
}

func TestGroupingVectors(t *testing.T) {
	v := loadGrouping(t).Grouping
	for _, c := range v.Normalize {
		if got := NormalizeMessage(c.In); got != c.Out {
			t.Errorf("NormalizeMessage(%q) = %q, want %q", c.In, got, c.Out)
		}
	}
	for _, c := range v.Hashes {
		h := Group(&c.Error)
		got := Hashes{App: h.App, System: h.System, Value: h.Value, Symbolicated: h.Symbolicated}
		want := Hashes{App: c.App, System: c.System, Value: c.Value, Symbolicated: c.Symbolicated}
		if digest(h.AppLines) != h.App || digest(h.ValueLines) != h.Value || (h.System != "" && digest(h.SystemLines) != h.System) {
			t.Errorf("%s: a hash isn't the digest of its lines", c.Name)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: Group = %+v, want %+v", c.Name, got, want)
		}
	}
	for _, s := range v.Sequences {
		found := map[string]IssueRef{}
		unsym := []bool{}
		var issues []int
		for _, e := range s.Errors {
			h := Group(&e)
			id, clear := Join(h, found)
			n := -1
			if id == "" {
				n = len(unsym)
				unsym = append(unsym, h.Unsymbolicated())
			} else {
				n, _ = strconv.Atoi(id)
			}
			if clear {
				unsym[n] = false
			}
			for _, k := range []string{h.App, h.System, h.Value} {
				if _, ok := found[k]; k != "" && !ok {
					found[k] = IssueRef{Issue: strconv.Itoa(n)}
				}
			}
			for k, r := range found {
				i, _ := strconv.Atoi(r.Issue)
				found[k] = IssueRef{Issue: r.Issue, Unsymbolicated: unsym[i]}
			}
			issues = append(issues, n)
		}
		if !reflect.DeepEqual(issues, s.Issues) || !reflect.DeepEqual(unsym, s.Unsymbolicated) {
			t.Errorf("%s: issues %v unsymbolicated %v, want %v %v", s.Name, issues, unsym, s.Issues, s.Unsymbolicated)
		}
	}
}
