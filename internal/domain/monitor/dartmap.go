package monitor

import (
	"encoding/json/v2"
	"errors"
	"strings"
)

// SymbolDartMap is a Flutter --save-obfuscation-map file, by the Dart build ID of the build it belongs to (ADR-0051 §9).
const SymbolDartMap = "dart_obfuscation"

// DartMap renames obfuscated Dart identifiers to their original names.
type DartMap map[string]string

// ParseDartMap reads Flutter's map: one JSON array of strings, each original name followed by its obfuscated name.
func ParseDartMap(raw []byte) (DartMap, error) {
	var flat []string
	if err := json.Unmarshal(raw, &flat); err != nil {
		return nil, errors.New("not a JSON array of strings")
	}
	if len(flat) == 0 || len(flat)%2 != 0 {
		return nil, errors.New("the array needs pairs of an original and an obfuscated name")
	}
	m := make(DartMap, len(flat)/2)
	for i := 0; i < len(flat); i += 2 {
		if flat[i] == "" || flat[i+1] == "" {
			return nil, errors.New("a name in the array is empty")
		}
		m[flat[i+1]] = flat[i]
	}
	return m, nil
}

// Encode is the stored lookup.
func (m DartMap) Encode() ([]byte, error) { return json.Marshal(m, json.Deterministic(true)) }

// DecodeDartMap reads a stored lookup.
func DecodeDartMap(data []byte) (DartMap, error) {
	var m DartMap
	return m, json.Unmarshal(data, &m)
}

// Rename maps each dot-separated part of name (a type, or Type.method) the map knows.
func (m DartMap) Rename(name string) string {
	if name == "" {
		return name
	}
	parts := strings.Split(name, ".")
	for i, p := range parts {
		if o, ok := m[p]; ok {
			parts[i] = o
		}
	}
	return strings.Join(parts, ".")
}
