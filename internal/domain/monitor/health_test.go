package monitor

import "testing"

func TestDurationPercentile(t *testing.T) {
	counts := func(at map[int]int64) []int64 {
		c := make([]int64, len(DurationBounds)+1)
		for i, n := range at {
			c[i] = n
		}
		return c
	}
	for _, c := range []struct {
		name   string
		counts []int64
		q      float64
		want   float64
		ok     bool
	}{
		{"none", counts(nil), 0.5, 0, false},
		{"all in 1 to 5 s: the median is halfway", counts(map[int]int64{1: 10}), 0.5, 3_000, true},
		{"p90 in the next bucket", counts(map[int]int64{1: 8, 2: 2}), 0.9, 7_500, true},
		{"under a second", counts(map[int]int64{0: 4}), 0.5, 500, true},
		{"a day or more reads as a day", counts(map[int]int64{len(DurationBounds): 3}), 0.5, 86_400_000, true},
	} {
		got, ok := DurationPercentile(c.counts, c.q)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: got %v, %v; want %v, %v", c.name, got, ok, c.want, c.ok)
		}
	}
}
