package monitor

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"testing"
	"time"
)

// FuzzDecodeBatch decodes arbitrary bodies: it must never panic, and an error
// it keeps holds only known context groups and members (ADR-0042).
func FuzzDecodeBatch(f *testing.F) {
	for _, c := range loadVectors(f).Batches {
		f.Add([]byte(c.Body))
	}
	f.Fuzz(func(t *testing.T, body []byte) {
		b, err := DecodeBatch(body, time.UnixMilli(1798675200000))
		if err != nil {
			return
		}
		for _, r := range b.Records {
			if r.Error == nil || r.Invalid {
				continue
			}
			for group, raw := range r.Error.Contexts {
				rules, ok := contextRules[group]
				var m map[string]jsontext.Value
				if !ok || json.Unmarshal(raw, &m) != nil {
					t.Fatalf("kept context group %q: %s", group, raw)
				}
				for k := range m {
					if _, ok := rules[k]; !ok {
						t.Fatalf("kept member %s.%s", group, k)
					}
				}
			}
		}
	})
}
