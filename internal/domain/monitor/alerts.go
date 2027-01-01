package monitor

import "encoding/json/jsontext"

// Monitor kinds and levels (ADR-0048).
const (
	KindIssue  = "issue"
	KindMetric = "metric"

	LevelOK       = "ok"
	LevelWarning  = "warning"
	LevelCritical = "critical"
)

// IssueTriggers are what an issue monitor can fire on, in the order a match names its reason.
var IssueTriggers = []string{"new", "regressed", "escalating", "frequency", "users"}

// IssueAlert is an issue monitor's rule as stored: it fires for one issue
// when any trigger holds and every filter passes.
type IssueAlert struct {
	Triggers []string `json:"triggers"`
	// EventCount and EventHours are the frequency trigger: seen that often in that many hours.
	EventCount int `json:"eventCount,omitzero"`
	EventHours int `json:"eventHours,omitzero"`
	// UserCount and UserDays are the users trigger: that many installations in that many days.
	UserCount int `json:"userCount,omitzero"`
	UserDays  int `json:"userDays,omitzero"`
	// Priorities, Platform and UnhandledOnly filter the issues; empty lets any through.
	Priorities    []string `json:"priorities,omitzero"`
	Platform      string   `json:"platform,omitzero"`
	UnhandledOnly bool     `json:"unhandledOnly,omitzero"`
}

// MetricAlert is a number monitor's rule as stored: an Explore measure over
// a window, with the levels it fires and resolves at.
type MetricAlert struct {
	Dataset       string `json:"dataset"`
	Measure       string `json:"measure"`
	Query         string `json:"query,omitzero"`
	WindowMinutes int    `json:"windowMinutes"`
	// Above fires when the value goes above the levels; otherwise below them.
	Above    bool     `json:"above,omitzero"`
	Critical float64  `json:"critical"`
	Warning  *float64 `json:"warning,omitzero"`
	Resolve  *float64 `json:"resolve,omitzero"`
	MinRows  int      `json:"minRows"`
	// Terms is Query as the Explore SQL reads it, compiled when the monitor is saved.
	Terms jsontext.Value `json:"terms"`
	// Channel and Platform are the query's channel: and platform: values, for the guardrail; "" for any.
	Channel  string `json:"channel,omitzero"`
	Platform string `json:"platform,omitzero"`
}

// Level is the monitor's level once its window holds value over rows rows, coming from current.
// Too few rows keep the current level, so a quiet window neither fires nor resolves.
func (m MetricAlert) Level(current string, value float64, rows int64) string {
	if rows < int64(max(m.MinRows, 1)) {
		return current
	}
	past := func(t float64) bool {
		if m.Above {
			return value > t
		}
		return value < t
	}
	switch {
	case past(m.Critical):
		return LevelCritical
	case m.Warning != nil && past(*m.Warning):
		return LevelWarning
	case current != LevelOK && m.Resolve != nil && (m.Above && value >= *m.Resolve || !m.Above && value <= *m.Resolve):
		return current
	}
	return LevelOK
}
