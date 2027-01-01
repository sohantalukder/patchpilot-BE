package monitor

import (
	"math"
	"regexp"
)

// Metric is a custom metric the app recorded (ADR-0053): a counter to add, one distribution value, or a gauge level.
type Metric struct {
	common
	Name  string            `json:"name"`
	Type  string            `json:"type"`
	Value float64           `json:"value"`
	Unit  string            `json:"unit,omitzero"`
	Tags  map[string]string `json:"tags,omitzero"`
}

var (
	metricName  = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._-]{0,127}$`)
	metricTypes = map[string]bool{"counter": true, "distribution": true, "gauge": true}
	metricUnits = map[string]bool{"": true, "none": true, "ms": true, "s": true, "byte": true, "kb": true, "mb": true, "percent": true, "count": true}
)

const (
	maxMetricValue   = 1e15
	maxCounterValue  = 1e9
	maxMetricTags    = 10
	maxMetricTagText = 256
)

func (m *Metric) check() bool {
	if !metricName.MatchString(m.Name) || !metricTypes[m.Type] || !metricUnits[m.Unit] || len(m.Tags) > maxMetricTags ||
		math.IsNaN(m.Value) || math.IsInf(m.Value, 0) || math.Abs(m.Value) > maxMetricValue ||
		(m.Type == "counter" && (m.Value < 0 || m.Value > maxCounterValue)) {
		return false
	}
	for k, v := range m.Tags {
		if k == "" || len(k) > 64 {
			return false
		}
		m.Tags[k] = textValue(k, v, maxMetricTagText)
	}
	return true
}
