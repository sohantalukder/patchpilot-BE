package monitor

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"reflect"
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
		Name   string                    `json:"name"`
		Now    int64                     `json:"now"`
		Body   jsontext.Value            `json:"body"`
		Raw    string                    `json:"raw"`
		Expect jsontext.Value            `json:"expect"`
		Out    map[string]jsontext.Value `json:"out"`
	} `json:"batches"`
}

func loadVectors(t testing.TB) vectorFile {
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
		checkOut(t, c.Name, c.Out, b)
	}
}

// checkOut compares what a vector's out names with the decoded batch.
func checkOut(t *testing.T, name string, out map[string]jsontext.Value, b Batch) {
	t.Helper()
	var e *Error
	var sp *Span
	for _, r := range b.Records {
		if r.Error != nil && e == nil {
			e = r.Error
		}
		if r.Span != nil && sp == nil {
			sp = r.Span
		}
	}
	for k, want := range out {
		var got any = b.Device
		switch k {
		case "contexts":
			got = e.Contexts
		case "steps":
			got = e.Steps
		case "sdkIntegrations":
			got = e.SDKIntegrations
		case "span":
			got = map[string]any{"description": sp.Description, "data": sp.Data}
		case "trace":
			got = e.Trace
		}
		g, err := json.Marshal(got, json.Deterministic(true))
		if err != nil {
			t.Fatal(err)
		}
		var a, w any
		if json.Unmarshal(g, &a) != nil || json.Unmarshal(want, &w) != nil || !reflect.DeepEqual(a, w) {
			t.Errorf("%s: %s = %s, want %s", name, k, g, want)
		}
	}
}
