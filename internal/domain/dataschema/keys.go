// Package dataschema holds the rules for data schema key definitions and for
// checking config values against them (ADR-0028 §1). It has no database code.
// Protocol limits (types, sizes, key names) come from internal/signing.
package dataschema

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"strconv"

	"github.com/sohantalukder/patchpilot/internal/signing"
)

// Limits on a schema beyond the protocol's.
const (
	MaxEnum        = 100
	MaxDescription = 500
)

// Key defines one config key: its type and default, and optional bounds.
type Key struct {
	Key         string           `json:"key"`
	Type        string           `json:"type"`
	Default     jsontext.Value   `json:"default"`
	Min         jsontext.Value   `json:"min,omitzero"`
	Max         jsontext.Value   `json:"max,omitzero"`
	Enum        []jsontext.Value `json:"enum,omitzero"`
	MaxLength   int              `json:"maxLength,omitzero"`
	Description string           `json:"description,omitzero"`
}

// ParseKeys strictly decodes and checks a JSON array of key definitions.
func ParseKeys(raw []byte) ([]Key, error) {
	var keys []Key
	if err := json.Unmarshal(raw, &keys, json.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("keys must be a JSON array of key definitions: %v", err)
	}
	if keys == nil {
		keys = []Key{}
	}
	if len(keys) > signing.MaxConfigKeys {
		return nil, fmt.Errorf("a schema has at most %d keys", signing.MaxConfigKeys)
	}
	seen := map[string]bool{}
	for _, k := range keys {
		if seen[k.Key] {
			return nil, fmt.Errorf("key %q is defined twice", k.Key)
		}
		seen[k.Key] = true
		if err := k.check(); err != nil {
			return nil, fmt.Errorf("key %q: %w", k.Key, err)
		}
	}
	return keys, nil
}

func (k Key) check() error {
	switch {
	case !signing.ConfigKeyPattern.MatchString(k.Key):
		return fmt.Errorf("a key name matches %s", signing.ConfigKeyPattern)
	case len(k.Description) > MaxDescription:
		return fmt.Errorf("a description is at most %d bytes", MaxDescription)
	case k.Type != "bool" && k.Type != "int" && k.Type != "double" && k.Type != "string" && k.Type != "json":
		return errors.New("type must be bool, int, double, string or json")
	case (len(k.Min) > 0 || len(k.Max) > 0) && k.Type != "int" && k.Type != "double":
		return errors.New("min and max apply to int and double keys only")
	case k.Enum != nil && k.Type != "int" && k.Type != "string":
		return errors.New("enum applies to int and string keys only")
	case k.Enum != nil && (len(k.Enum) < 1 || len(k.Enum) > MaxEnum):
		return fmt.Errorf("enum lists 1 to %d values", MaxEnum)
	case k.MaxLength != 0 && (k.Type != "string" || k.MaxLength < 1 || k.MaxLength > signing.MaxStringValue):
		return fmt.Errorf("maxLength applies to string keys only, 1 to %d bytes", signing.MaxStringValue)
	}
	for _, b := range []jsontext.Value{k.Min, k.Max} {
		if len(b) > 0 {
			if err := typed(k.Type, b); err != nil {
				return fmt.Errorf("min and max must be %s values", k.Type)
			}
		}
	}
	if len(k.Min) > 0 && len(k.Max) > 0 && compare(k.Type, k.Min, k.Max) > 0 {
		return errors.New("min is above max")
	}
	seen := map[string]bool{}
	for _, e := range k.Enum {
		if err := typed(k.Type, e); err != nil {
			return fmt.Errorf("enum values must be %s values", k.Type)
		}
		if seen[canonical(k.Type, e)] {
			return errors.New("enum values must be distinct")
		}
		seen[canonical(k.Type, e)] = true
	}
	if len(k.Default) == 0 {
		return errors.New("a default is required")
	}
	if err := k.Check(k.Default); err != nil {
		return fmt.Errorf("default: %w", err)
	}
	return nil
}

// typed checks v as a protocol value of type t.
func typed(t string, v jsontext.Value) error {
	return signing.TypedValue{Type: t, Value: v}.Check()
}

// compare orders two numbers of type t (int or double) that passed typed.
func compare(t string, a, b jsontext.Value) int {
	if t == "int" {
		x, _ := strconv.ParseInt(string(a), 10, 64)
		y, _ := strconv.ParseInt(string(b), 10, 64)
		return cmp(x, y)
	}
	x, _ := strconv.ParseFloat(string(a), 64)
	y, _ := strconv.ParseFloat(string(b), 64)
	return cmp(x, y)
}

func cmp[T int64 | float64](x, y T) int {
	switch {
	case x < y:
		return -1
	case x > y:
		return 1
	}
	return 0
}

// canonical is a comparable form of an int or string value: the parsed
// integer or the unescaped string, so "a" and "a" are the same.
func canonical(t string, v jsontext.Value) string {
	if t == "int" {
		n, _ := strconv.ParseInt(string(v), 10, 64)
		return strconv.FormatInt(n, 10)
	}
	var s string
	_ = json.Unmarshal(v, &s)
	return s
}
