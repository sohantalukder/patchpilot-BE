package monitor

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"math"
	"regexp"
)

// rule is what one known member of a context group or the device may hold: kind
// '"' text of at most text bytes (or one of enum), '0' a number above `above`
// (or at least min when floor) and at most max, whole for integers, 'b' a boolean.
type rule struct {
	kind  byte
	text  int
	enum  map[string]bool
	above float64
	floor bool
	max   float64
	whole bool
}

// value checks v against r and returns it cleaned.
func (r rule) value(v jsontext.Value) (any, bool) {
	kind := byte(v.Kind())
	if kind == 't' || kind == 'f' {
		kind = 'b'
	}
	if kind != r.kind {
		return nil, false
	}
	switch r.kind {
	case 'b':
		return kind == 'b' && v.Kind() == 't', true
	case '0':
		var f float64
		if json.Unmarshal(v, &f) != nil || math.IsNaN(f) || f > r.max || (r.floor && f < r.above) || (!r.floor && f <= r.above) || (r.whole && f != math.Trunc(f)) {
			return nil, false
		}
		if r.whole {
			return int64(f), true
		}
		return f, true
	}
	var s string
	if json.Unmarshal(v, &s, jsontext.AllowInvalidUTF8(true)) != nil {
		return nil, false
	}
	if r.enum != nil {
		return s, r.enum[s]
	}
	s = clean(s, r.text)
	return s, s != ""
}

var (
	text   = func(n int) rule { return rule{kind: '"', text: n} }
	flag   = rule{kind: 'b'}
	themes = map[string]bool{"light": true, "dark": true}
	modes  = map[string]bool{"debug": true, "profile": true, "release": true}
)

// contextRules lists each known context group and its members (monitor-v1 "Contexts", ADR-0042).
var contextRules = map[string]map[string]rule{
	"app": {"name": text(128), "identifier": text(128), "startTime": {kind: '0', max: math.MaxInt64, whole: true},
		"memoryUsedBytes": {kind: '0', floor: true, max: math.MaxInt64, whole: true}},
	"os":      {"theme": {kind: '"', enum: themes}},
	"culture": {"locale": text(35), "timezone": text(64), "calendar": text(32), "is24Hour": flag},
	"accessibility": {"fontScale": {kind: '0', max: 10}, "boldText": flag, "reduceMotion": flag, "highContrast": flag,
		"invertColors": flag, "screenReader": flag},
	"runtime": {"name": text(32), "version": text(64), "engine": text(32), "engineVersion": text(64), "mode": {kind: '"', enum: modes}},
}

// contexts keeps the known groups and, in each, the known members that pass
// their rule; an empty group is dropped. It never makes a record invalid.
func contexts(in map[string]jsontext.Value) map[string]jsontext.Value {
	out := map[string]jsontext.Value{}
	for group, raw := range in {
		rules, known := contextRules[group]
		var m map[string]jsontext.Value
		if !known || raw.Kind() != '{' || json.Unmarshal(raw, &m, jsontext.AllowInvalidUTF8(true)) != nil {
			continue
		}
		kept := map[string]any{}
		for k, v := range m {
			if r, ok := rules[k]; ok {
				if x, ok := r.value(v); ok {
					kept[k] = x
				}
			}
		}
		if len(kept) == 0 {
			continue
		}
		if b, err := json.Marshal(kept, json.Deterministic(true)); err == nil {
			out[group] = b
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

var integrationName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{0,39}$`)

// integrations keeps the first 32 valid integration names.
func integrations(in []string) []string {
	var out []string
	for _, n := range in {
		if integrationName.MatchString(n) && len(out) < 32 {
			out = append(out, n)
		}
	}
	return out
}
