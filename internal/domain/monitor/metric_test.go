package monitor

import (
	"encoding/json/jsontext"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestMetricRecords(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	at := func(ms int64) time.Time { return time.UnixMilli(ms) }
	rec := func(body string) Record {
		id := uuid.Must(uuid.NewV7())
		raw := fmt.Sprintf(`{"id":%q,"kind":"metric","time":%d,"session":0,%s}`, id, now.Add(-time.Minute).UnixMilli(), body)
		return decodeRecord(jsontext.Value(raw), 1, "android", now, at)
	}
	good := rec(`"name":"checkout.total_ms","type":"distribution","value":1840.5,"unit":"ms","tags":{"plan":"pro","password":"hunter2"}`)
	if good.Invalid || good.Metric == nil || good.Metric.Value != 1840.5 || good.Metric.Tags["plan"] != "pro" || good.Metric.Tags["password"] != "[redacted]" {
		t.Fatalf("metric = %+v %+v", good, good.Metric)
	}
	if r := rec(`"name":"cart.items","type":"counter","value":1`); r.Invalid || r.Metric.Unit != "" {
		t.Fatalf("counter = %+v", r)
	}
	for _, bad := range []string{
		`"name":"1bad","type":"counter","value":1`,
		`"name":"ok","type":"set","value":1`,
		`"name":"ok","type":"counter","value":-1`,
		`"name":"ok","type":"gauge","value":1e16`,
		`"name":"ok","type":"gauge","value":1,"unit":"hours"`,
		`"name":"ok","type":"gauge","value":1,"tags":{"a":"1","b":"1","c":"1","d":"1","e":"1","f":"1","g":"1","h":"1","i":"1","j":"1","k":"1"}`,
		`"name":"ok","type":"gauge","value":1,"other":true`,
	} {
		if r := rec(bad); !r.Invalid {
			t.Errorf("%s is valid", bad)
		}
	}
	r, _ := ParseScrubRules("key: plan\ntext: secret-*")
	m := &Metric{Tags: map[string]string{"plan": "pro", "note": "secret-1"}}
	r.Metric(m)
	if _, ok := m.Tags["plan"]; ok || m.Tags["note"] != "[filtered]" {
		t.Errorf("scrubbed tags = %v", m.Tags)
	}
}
