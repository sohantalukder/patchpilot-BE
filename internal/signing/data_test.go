package signing

import (
	"encoding/json/jsontext"
	"errors"
	"strings"
	"testing"
)

func testDataManifest() DataManifest {
	on := "on"
	return DataManifest{DataVersion: 1, AppID: "0190a000-0000-7000-8000-00000000000a", Platform: "ios",
		RevisionID: "0190a000-0000-7000-8000-000000000401", Schema: SchemaRef{Name: "main", Major: 2},
		Config: map[string]TypedValue{"title": {Type: "string", Value: jsontext.Value(`"hi"`)}, "limit": {Type: "int", Value: jsontext.Value(`3`)}},
		Flags: []Flag{
			{Key: "zeta", Variants: map[string]TypedValue{"on": {Type: "bool", Value: jsontext.Value(`true`)}}, Default: "on", Seed: "seed-zeta-000000", Rules: []Rule{}},
			{Key: "alpha", Variants: map[string]TypedValue{"on": {Type: "bool", Value: jsontext.Value(`true`)}, "off": {Type: "bool", Value: jsontext.Value(`false`)}},
				Default: "off", Seed: "seed-alpha-00000", Rules: []Rule{{Conditions: []Condition{}, Variant: &on}}},
		},
		Resources: []Resource{
			{Artifact: Artifact{Path: "img/b.png", SHA256: strings.Repeat("b", 64), SizeBytes: 10}, ContentType: "image/png"},
			{Artifact: Artifact{Path: "a.json", SHA256: strings.Repeat("a", 64), SizeBytes: 10}, ContentType: "application/json"},
		},
		CreatedAt: "2027-05-01T00:00:00Z"}
}

func TestBuildDataManifestSortsAndRoundTrips(t *testing.T) {
	b, err := BuildDataManifest(testDataManifest())
	if err != nil {
		t.Fatal(err)
	}
	m, err := ParseDataManifest(b)
	if err != nil {
		t.Fatal(err)
	}
	if m.Flags[0].Key != "alpha" || m.Resources[0].Path != "a.json" {
		t.Fatalf("not sorted: %s", b)
	}
	again, _ := BuildDataManifest(*m)
	if string(again) != string(b) {
		t.Fatalf("canonical bytes differ:\n%s\n%s", b, again)
	}
	empty := testDataManifest()
	empty.Config, empty.Flags, empty.Resources = nil, nil, nil
	if b, err := BuildDataManifest(empty); err != nil || !strings.Contains(string(b), `"config":{},"flags":[],"resources":[]`) {
		t.Fatalf("empty manifest: %s, %v", b, err)
	}
	if _, err := ParseDataManifest([]byte(strings.Replace(string(b), `"resources":[`, `"resources":null,"x":[`, 1))); err == nil {
		t.Fatal("null resources accepted")
	}
}

func TestDataManifestRules(t *testing.T) {
	s := func(v string) *string { return &v }
	for name, c := range map[string]struct {
		change func(*DataManifest)
		want   error
	}{
		"executable extension in any case": {func(m *DataManifest) { m.Resources[0].Path = "lib/x.SO" }, ErrPath},
		"case-only duplicate path":         {func(m *DataManifest) { m.Resources[1].Path = "IMG/b.png" }, ErrPath},
		"svg allowed":                      {func(m *DataManifest) { m.Resources[0].ContentType = "image/svg+xml" }, nil},
		"html refused":                     {func(m *DataManifest) { m.Resources[0].ContentType = "text/html" }, ErrParse},
		"resource too large":               {func(m *DataManifest) { m.Resources[0].SizeBytes = MaxResourceBytes + 1 }, ErrParse},
		"schema major zero":                {func(m *DataManifest) { m.Schema.Major = 0 }, ErrParse},
		"bad config key":                   {func(m *DataManifest) { m.Config["9lives"] = TypedValue{Type: "bool", Value: jsontext.Value(`true`)} }, ErrParse},
		"duplicate flag key":               {func(m *DataManifest) { m.Flags[0].Key = "alpha" }, ErrParse},
		"variants of mixed type": {func(m *DataManifest) {
			m.Flags[1].Variants["off"] = TypedValue{Type: "int", Value: jsontext.Value(`0`)}
		}, ErrParse},
		"rule with split and variant": {func(m *DataManifest) {
			m.Flags[1].Rules[0].Split = []Split{{Variant: "on", BasisPoints: 10000}}
		}, ErrParse},
		"rule with neither": {func(m *DataManifest) { m.Flags[1].Rules[0].Variant = nil }, ErrParse},
		"split under 10000": {func(m *DataManifest) {
			m.Flags[1].Rules[0] = Rule{Conditions: []Condition{}, Split: []Split{{"on", 5000}, {"off", 4999}}}
		}, ErrParse},
		"split names a variant twice": {func(m *DataManifest) {
			m.Flags[1].Rules[0] = Rule{Conditions: []Condition{}, Split: []Split{{"on", 5000}, {"on", 5000}}}
		}, ErrParse},
		"attribute without name": {func(m *DataManifest) {
			m.Flags[1].Rules[0].Conditions = []Condition{{Field: "attribute", Op: "eq", Value: s("x")}}
		}, ErrParse},
		"platform with name": {func(m *DataManifest) {
			m.Flags[1].Rules[0].Conditions = []Condition{{Field: "platform", Name: s("x"), Op: "eq", Value: s("ios")}}
		}, ErrParse},
		"appVersion eq": {func(m *DataManifest) {
			m.Flags[1].Rules[0].Conditions = []Condition{{Field: "appVersion", Op: "eq", Value: s("1.0.0")}}
		}, ErrParse},
		"appVersion with prerelease": {func(m *DataManifest) {
			m.Flags[1].Rules[0].Conditions = []Condition{{Field: "appVersion", Op: "gte", Value: s("1.0.0-beta")}}
		}, ErrParse},
		"in with duplicates": {func(m *DataManifest) {
			m.Flags[1].Rules[0].Conditions = []Condition{{Field: "channel", Op: "in", Values: []string{"beta", "beta"}}}
		}, ErrParse},
		"in with value": {func(m *DataManifest) {
			m.Flags[1].Rules[0].Conditions = []Condition{{Field: "channel", Op: "in", Value: s("beta"), Values: []string{"beta"}}}
		}, ErrParse},
		"attribute value too long": {func(m *DataManifest) {
			m.Flags[1].Rules[0].Conditions = []Condition{{Field: "attribute", Name: s("tier"), Op: "eq", Value: s(strings.Repeat("x", MaxAttributeValue+1))}}
		}, ErrParse},
		"valid conditions": {func(m *DataManifest) {
			m.Flags[1].Rules[0].Conditions = []Condition{{Field: "attribute", Name: s("tier"), Op: "in", Values: []string{"gold", "silver"}},
				{Field: "appVersion", Op: "lt", Value: s("10.0.0")}, {Field: "platform", Op: "eq", Value: s("ios")}}
		}, nil},
	} {
		m := testDataManifest()
		c.change(&m)
		_, err := BuildDataManifest(m)
		if (c.want == nil) != (err == nil) || (c.want != nil && !errors.Is(err, c.want)) {
			t.Errorf("%s: got %v, want %v", name, err, c.want)
		}
	}
}
