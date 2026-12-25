package dataschema

import (
	"encoding/json/jsontext"
	"strings"
	"testing"
)

const schemaKeys = `[
 {"key":"banner.text","type":"string","default":"Hi","maxLength":8,"description":"Home banner"},
 {"key":"maxItems","type":"int","default":5,"min":1,"max":10},
 {"key":"ratio","type":"double","default":0.5,"min":0,"max":1},
 {"key":"theme","type":"string","default":"light","enum":["light","dark"]},
 {"key":"level","type":"int","default":2,"enum":[1,2,3]},
 {"key":"newCheckout","type":"bool","default":false},
 {"key":"layout","type":"json","default":{"cols":2}}
]`

func TestResolveValues(t *testing.T) {
	keys, err := ParseKeys([]byte(schemaKeys))
	if err != nil {
		t.Fatal(err)
	}
	ok := map[string]jsontext.Value{"maxItems": jsontext.Value("10"), "ratio": jsontext.Value("1e-1"), "theme": jsontext.Value(`"dark"`)}
	got, err := Resolve(keys, ok)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 7 || string(got["banner.text"].Value) != `"Hi"` || got["banner.text"].Type != "string" || string(got["maxItems"].Value) != "10" {
		t.Fatalf("resolved %v", got)
	}
	for name, tc := range map[string]struct {
		key, value, want string
	}{
		"type int as string":  {"maxItems", `"5"`, "not a valid int"},
		"int with fraction":   {"maxItems", `5.0`, "not a valid int"},
		"int below min":       {"maxItems", `0`, "below the minimum 1"},
		"int above max":       {"maxItems", `11`, "above the maximum 10"},
		"double above max":    {"ratio", `1.0001`, "above the maximum 1"},
		"double overflow":     {"ratio", `1e400`, "not a valid double"},
		"string enum":         {"theme", `"blue"`, "not one of the allowed values"},
		"int enum":            {"level", `4`, "not one of the allowed values"},
		"string too long":     {"banner.text", `"123456789"`, "longer than 8 bytes"},
		"bool as number":      {"newCheckout", `1`, "not a valid bool"},
		"unknown key":         {"nope", `1`, `"nope" is not a key`},
		"json null is a json": {"layout", `null`, ""},
	} {
		_, err := Resolve(keys, map[string]jsontext.Value{tc.key: jsontext.Value(tc.value)})
		if tc.want == "" {
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
}

func TestEnumMatchesEscapedStrings(t *testing.T) {
	keys, err := ParseKeys([]byte(`[{"key":"mode","type":"string","default":"a","enum":["a","b"]}]`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(keys, map[string]jsontext.Value{"mode": jsontext.Value(`"b"`)}); err != nil {
		t.Fatalf("escaped enum value refused: %v", err)
	}
}
