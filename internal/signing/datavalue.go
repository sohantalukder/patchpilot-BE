package signing

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"math"
	"regexp"
	"strconv"
)

// Limits on typed values (config entries and flag variants).
const (
	MaxStringValue = 4096
	MaxJSONValue   = 64 << 10
	MaxJSONDepth   = 32
)

// TypedValue is a config value or a flag variant: a type and a JSON value of that type.
type TypedValue struct {
	Type  string         `json:"type"`
	Value jsontext.Value `json:"value"`
}

// intPattern is a JSON integer literal: no fraction, no exponent.
var intPattern = regexp.MustCompile(`^-?(0|[1-9][0-9]*)$`)

// Check reports whether v is a valid typed value within the protocol's limits.
func (v TypedValue) Check() error { return v.check() }

func (v TypedValue) check() error {
	raw := v.Value
	if len(raw) == 0 {
		return fail(ErrParse, "a typed value needs a value")
	}
	switch v.Type {
	case "bool":
		if raw.Kind() == 't' || raw.Kind() == 'f' {
			return nil
		}
	case "int":
		if intPattern.Match(raw) {
			if _, err := strconv.ParseInt(string(raw), 10, 64); err == nil {
				return nil
			}
		}
	case "double":
		if raw.Kind() == '0' {
			if f, err := strconv.ParseFloat(string(raw), 64); err == nil && !math.IsInf(f, 0) {
				return nil
			}
		}
	case "string":
		var s string
		if raw.Kind() == '"' && json.Unmarshal(raw, &s) == nil && len(s) <= MaxStringValue {
			return nil
		}
	case "json":
		if len(raw) <= MaxJSONValue && jsonDepth(raw) <= MaxJSONDepth {
			return nil
		}
	default:
		return fail(ErrParse, "type must be bool, int, double, string or json")
	}
	return fail(ErrParse, "value is not a valid %s within its limits", v.Type)
}

// jsonDepth is the deepest nesting of objects and arrays in raw (a scalar is 0).
func jsonDepth(raw jsontext.Value) int {
	dec := jsontext.NewDecoder(bytes.NewReader(raw))
	deepest := 0
	for {
		if _, err := dec.ReadToken(); err != nil {
			return deepest
		}
		deepest = max(deepest, dec.StackDepth())
	}
}
