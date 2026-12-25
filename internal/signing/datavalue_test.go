package signing

import (
	"encoding/json/jsontext"
	"strings"
	"testing"
)

func TestTypedValueLimits(t *testing.T) {
	deep := strings.Repeat("[", MaxJSONDepth) + strings.Repeat("]", MaxJSONDepth)
	for _, c := range []struct {
		typ, value string
		ok         bool
	}{
		{"bool", `true`, true},
		{"bool", `"true"`, false},
		{"bool", `null`, false},
		{"int", `9223372036854775807`, true},
		{"int", `-9223372036854775808`, true},
		{"int", `9223372036854775808`, false},
		{"int", `1.0`, false},
		{"int", `1e3`, false},
		{"double", `1.5e300`, true},
		{"double", `7`, true},
		{"double", `1e400`, false},
		{"double", `"1.5"`, false},
		{"string", `"` + strings.Repeat("a", MaxStringValue) + `"`, true},
		{"string", `"` + strings.Repeat("a", MaxStringValue+1) + `"`, false},
		{"string", `"é"`, true},
		{"json", `{"a":[1,{"b":null}]}`, true},
		{"json", `null`, true},
		{"json", deep, true},
		{"json", "[" + deep + "]", false},
		{"json", `"` + strings.Repeat("a", MaxJSONValue-2) + `"`, true},
		{"json", `"` + strings.Repeat("a", MaxJSONValue-1) + `"`, false},
		{"float", `1`, false},
		{"string", ``, false},
	} {
		err := TypedValue{Type: c.typ, Value: jsontext.Value(c.value)}.check()
		if (err == nil) != c.ok {
			t.Errorf("%s %.40s: got %v, want ok=%v", c.typ, c.value, err, c.ok)
		}
	}
}

// The strict decoder must apply to values nested in a typed value, too.
func TestTypedValueDecodeRejectsDuplicateNames(t *testing.T) {
	var v TypedValue
	if err := decodeStrict([]byte(`{"type":"json","value":{"a":1,"a":2}}`), &v); err == nil {
		t.Fatal("duplicate name inside a json value accepted")
	}
	if err := decodeStrict([]byte(`{"type":"json","value": [1, 2] }`), &v); err != nil || string(v.Value) != `[1, 2]` {
		t.Fatalf("value bytes %q, %v", v.Value, err)
	}
}
