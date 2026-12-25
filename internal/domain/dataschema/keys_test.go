package dataschema

import (
	"strings"
	"testing"
)

func TestParseKeysRefusesBadDefinitions(t *testing.T) {
	for name, tc := range map[string]struct{ keys, want string }{
		"not an array":          {`{}`, "JSON array"},
		"unknown field":         {`[{"key":"a","type":"int","default":1,"step":2}]`, "JSON array"},
		"duplicate field":       {`[{"key":"a","type":"int","default":1,"default":2}]`, "JSON array"},
		"bad key name":          {`[{"key":"A b","type":"int","default":1}]`, "key name"},
		"repeated key":          {`[{"key":"a","type":"int","default":1},{"key":"a","type":"int","default":1}]`, "defined twice"},
		"unknown type":          {`[{"key":"a","type":"float","default":1}]`, "type must be"},
		"no default":            {`[{"key":"a","type":"int"}]`, "default is required"},
		"default wrong type":    {`[{"key":"a","type":"bool","default":"yes"}]`, "default: not a valid bool"},
		"min on string":         {`[{"key":"a","type":"string","default":"x","min":1}]`, "int and double keys only"},
		"min above max":         {`[{"key":"a","type":"int","default":1,"min":5,"max":2}]`, "min is above max"},
		"default out of range":  {`[{"key":"a","type":"int","default":9,"min":1,"max":5}]`, "above the maximum"},
		"enum on bool":          {`[{"key":"a","type":"bool","default":true,"enum":[true]}]`, "int and string keys only"},
		"empty enum":            {`[{"key":"a","type":"string","default":"x","enum":[]}]`, "1 to 100"},
		"repeated enum":         {`[{"key":"a","type":"string","default":"x","enum":["x","x"]}]`, "distinct"},
		"default not in enum":   {`[{"key":"a","type":"string","default":"z","enum":["x"]}]`, "allowed values"},
		"maxLength on int":      {`[{"key":"a","type":"int","default":1,"maxLength":3}]`, "maxLength"},
		"maxLength over limit":  {`[{"key":"a","type":"string","default":"x","maxLength":4097}]`, "maxLength"},
		"long description":      {`[{"key":"a","type":"int","default":1,"description":"` + strings.Repeat("d", 501) + `"}]`, "description"},
		"min not an int":        {`[{"key":"a","type":"int","default":1,"min":0.5}]`, "must be int values"},
		"json default too deep": {`[{"key":"a","type":"json","default":` + strings.Repeat("[", 33) + strings.Repeat("]", 33) + `}]`, "not a valid json"},
	} {
		if _, err := ParseKeys([]byte(tc.keys)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %q", name, err, tc.want)
		}
	}
	if keys, err := ParseKeys([]byte(`[]`)); err != nil || len(keys) != 0 {
		t.Fatalf("an empty schema is valid: %v %v", keys, err)
	}
}
