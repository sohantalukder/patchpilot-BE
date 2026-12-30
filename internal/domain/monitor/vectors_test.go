package monitor

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"testing"
	"time"
)

// The monitor-v1 vectors are shared with the Kotlin and Swift monitor cores (ADR-0036).
const vectorsFile = "../../../docs/spec/vectors/monitor-v1.json"

type vectorFile struct {
	Description string `json:"description"`
	Strings     []struct {
		In  string `json:"in"`
		Max int    `json:"max"`
		Out string `json:"out"`
	} `json:"strings"`
	SecretKeys []struct {
		Key    string `json:"key"`
		Secret bool   `json:"secret"`
	} `json:"secretKeys"`
	Redact  []struct{ In, Out string } `json:"redact"`
	Trace   []struct{ In, Out string } `json:"trace"`
	Batches []struct {
		Name   string         `json:"name"`
		Now    int64          `json:"now"`
		Body   jsontext.Value `json:"body"`
		Raw    string         `json:"raw"`
		Expect jsontext.Value `json:"expect"`
	} `json:"batches"`
}

func loadVectors(t *testing.T) vectorFile {
	t.Helper()
	b, err := os.ReadFile(vectorsFile)
	if err != nil {
		t.Fatal(err)
	}
	var v vectorFile
	if err := json.Unmarshal(b, &v, json.MatchCaseInsensitiveNames(true)); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestVectors(t *testing.T) {
	v := loadVectors(t)
	for _, c := range v.Strings {
		if got := clean(c.In, c.Max); got != c.Out {
			t.Errorf("clean(%q, %d) = %q, want %q", c.In, c.Max, got, c.Out)
		}
	}
	for _, c := range v.SecretKeys {
		if got := secretKey(c.Key); got != c.Secret {
			t.Errorf("secretKey(%q) = %v, want %v", c.Key, got, c.Secret)
		}
	}
	for _, c := range v.Redact {
		if got := redactText(c.In); got != c.Out {
			t.Errorf("redact(%q) = %q, want %q", c.In, got, c.Out)
		}
	}
	for _, c := range v.Trace {
		if got := redactTrace(c.In); got != c.Out {
			t.Errorf("redactTrace(%q) = %q, want %q", c.In, got, c.Out)
		}
	}
	for _, c := range v.Batches {
		body := []byte(c.Raw)
		if c.Body != nil {
			body = c.Body
		}
		b, err := DecodeBatch(body, time.UnixMilli(c.Now))
		var want []string
		if string(c.Expect) == `"batch"` {
			if err == nil {
				t.Errorf("%s: decoded, want a batch-level problem", c.Name)
			}
			continue
		}
		if err := json.Unmarshal(c.Expect, &want); err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		if err != nil {
			t.Errorf("%s: %v", c.Name, err)
			continue
		}
		if len(b.Records) != len(want) {
			t.Errorf("%s: %d records, want %d", c.Name, len(b.Records), len(want))
			continue
		}
		for i, r := range b.Records {
			if got := map[bool]string{true: "invalid", false: "valid"}[r.Invalid]; got != want[i] {
				t.Errorf("%s: record %d is %s, want %s", c.Name, i, got, want[i])
			}
		}
	}
}
