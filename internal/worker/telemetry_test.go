package worker

import (
	"testing"
	"time"
)

func TestTripped(t *testing.T) {
	cases := []struct {
		name                string
		started, rolledBack int64
		minStarts, maxBP    int32
		want                bool
	}{
		{"below the minimum sample never trips", 499, 499, 500, 100, false},
		{"at the maximum rate does not trip", 1000, 10, 500, 100, false},
		{"one above the maximum trips", 1000, 11, 500, 100, true},
		{"exactly the minimum sample counts", 500, 6, 500, 100, true},
		{"no rollbacks", 100000, 0, 500, 1, false},
	}
	for _, c := range cases {
		if got := Tripped(c.started, c.rolledBack, c.minStarts, c.maxBP); got != c.want {
			t.Errorf("%s: Tripped = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestRecomputable(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	day := func(daysAgo int) time.Time { return time.Date(2026, 12, 25-daysAgo, 0, 0, 0, 0, time.UTC) }
	if !recomputable(day(0), now) || !recomputable(day(89), now) {
		t.Error("days inside retention must be recomputed")
	}
	if recomputable(day(90), now) || recomputable(day(400), now) {
		t.Error("days whose raw events may be deleted must keep their rollup")
	}
}
