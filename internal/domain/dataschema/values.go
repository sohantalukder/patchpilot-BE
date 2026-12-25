package dataschema

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"

	"github.com/sohantalukder/patchpilot/internal/signing"
)

// Check reports whether v is a valid value for k: its type, then its range,
// enum and length. The error names what is wrong, not the key.
func (k Key) Check(v jsontext.Value) error {
	if err := typed(k.Type, v); err != nil {
		return fmt.Errorf("not a valid %s value", k.Type)
	}
	if len(k.Min) > 0 && compare(k.Type, v, k.Min) < 0 {
		return fmt.Errorf("below the minimum %s", k.Min)
	}
	if len(k.Max) > 0 && compare(k.Type, v, k.Max) > 0 {
		return fmt.Errorf("above the maximum %s", k.Max)
	}
	if k.Enum != nil && !slices.ContainsFunc(k.Enum, func(e jsontext.Value) bool { return canonical(k.Type, e) == canonical(k.Type, v) }) {
		return fmt.Errorf("not one of the allowed values")
	}
	if k.MaxLength > 0 {
		var s string
		if err := json.Unmarshal(v, &s); err != nil || len(s) > k.MaxLength {
			return fmt.Errorf("longer than %d bytes", k.MaxLength)
		}
	}
	return nil
}

// Resolve turns plain JSON values into the typed config of a revision: every
// schema key gets its value, or its default when values leaves it out. Keys
// the schema doesn't define are refused.
func Resolve(keys []Key, values map[string]jsontext.Value) (map[string]signing.TypedValue, error) {
	byName := make(map[string]Key, len(keys))
	for _, k := range keys {
		byName[k.Key] = k
	}
	for name := range values {
		if _, ok := byName[name]; !ok {
			return nil, fmt.Errorf("%q is not a key of this schema", name)
		}
	}
	out := make(map[string]signing.TypedValue, len(keys))
	for _, k := range keys {
		v, ok := values[k.Key]
		if !ok {
			v = k.Default
		}
		if err := k.Check(v); err != nil {
			return nil, fmt.Errorf("%s: %w", k.Key, err)
		}
		out[k.Key] = signing.TypedValue{Type: k.Type, Value: v}
	}
	return out, nil
}
