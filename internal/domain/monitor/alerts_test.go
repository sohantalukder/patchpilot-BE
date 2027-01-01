package monitor

import "testing"

func TestMetricLevel(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	crashFree := MetricAlert{Critical: 98, Warning: f(99), Resolve: f(99.5), MinRows: 200}
	slowStart := MetricAlert{Above: true, Critical: 3000, MinRows: 1}
	for _, c := range []struct {
		name    string
		m       MetricAlert
		current string
		value   float64
		rows    int64
		want    string
	}{
		{"healthy", crashFree, LevelOK, 99.8, 500, LevelOK},
		{"below warning", crashFree, LevelOK, 98.5, 500, LevelWarning},
		{"below critical", crashFree, LevelWarning, 97, 500, LevelCritical},
		{"too few sessions keep critical", crashFree, LevelCritical, 100, 10, LevelCritical},
		{"too few sessions never fire", crashFree, LevelOK, 50, 10, LevelOK},
		{"critical eases to warning", crashFree, LevelCritical, 98.5, 500, LevelWarning},
		{"not yet past resolve", crashFree, LevelCritical, 99.2, 500, LevelCritical},
		{"past resolve", crashFree, LevelCritical, 99.6, 500, LevelOK},
		{"above the critical level", slowStart, LevelOK, 3200, 3, LevelCritical},
		{"no warning, no resolve: back under resolves", slowStart, LevelCritical, 2900, 3, LevelOK},
		{"no rows", slowStart, LevelCritical, 0, 0, LevelCritical},
	} {
		if got := c.m.Level(c.current, c.value, c.rows); got != c.want {
			t.Errorf("%s: Level(%s, %v, %d) = %s, want %s", c.name, c.current, c.value, c.rows, got, c.want)
		}
	}
}
