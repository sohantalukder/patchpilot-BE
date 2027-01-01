package monitor

// DurationBounds are the upper bounds, in milliseconds, of the session length
// buckets the release health counters keep (ADR-0049 §6): bucket 0 is below
// 1 s, bucket i is from bound i-1 to bound i, and the last is 24 hours or more.
var DurationBounds = []int64{1_000, 5_000, 10_000, 30_000, 60_000, 120_000, 300_000, 600_000, 1_200_000, 1_800_000,
	3_600_000, 7_200_000, 14_400_000, 43_200_000, 86_400_000}

// DurationPercentile estimates the q-th quantile (0 to 1) of session lengths
// from bucket counts, interpolating within the bucket it falls in. ok is
// false when there are no ended sessions.
func DurationPercentile(counts []int64, q float64) (ms float64, ok bool) {
	var total int64
	for _, c := range counts {
		total += c
	}
	if total == 0 {
		return 0, false
	}
	rank := q * float64(total)
	var seen int64
	for i, c := range counts {
		if c == 0 || float64(seen+c) < rank {
			seen += c
			continue
		}
		lo, hi := 0.0, 0.0
		if i > 0 {
			lo = float64(DurationBounds[i-1])
		}
		if i >= len(DurationBounds) {
			return lo, true
		}
		hi = float64(DurationBounds[i])
		return lo + (hi-lo)*(rank-float64(seen))/float64(c), true
	}
	return float64(DurationBounds[len(DurationBounds)-1]), true
}
