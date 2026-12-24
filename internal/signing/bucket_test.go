package signing

import (
	"strconv"
	"testing"
)

func TestBucketRolloutMath(t *testing.T) {
	const app, ch, seed = "0190a000-0000-7000-8000-00000000000a", "production", "seed-for-bucket-tests"
	const n = 100_000
	counts := map[int]int{}
	steps := []int{0, 100, 500, 1000, 2500, 5000, 10000}
	for i := range n {
		inst := "install-" + strconv.Itoa(i)
		b := Bucket(app, ch, seed, inst)
		if b < 0 || b > 9999 {
			t.Fatalf("bucket %d out of range", b)
		}
		if again := Bucket(app, ch, seed, inst); again != b {
			t.Fatalf("bucket not deterministic: %d then %d", b, again)
		}
		was := false
		for _, bp := range steps {
			in := Eligible(b, bp)
			if was && !in {
				t.Fatalf("%s left the rollout when it grew to %d bp", inst, bp)
			}
			was = in
			if in {
				counts[bp]++
			}
		}
	}
	if counts[0] != 0 || counts[10000] != n {
		t.Fatalf("0%% reached %d, 100%% reached %d of %d", counts[0], counts[10000], n)
	}
	for _, bp := range steps[1 : len(steps)-1] {
		got, want := float64(counts[bp])/n, float64(bp)/10000
		if got < want-0.01 || got > want+0.01 {
			t.Errorf("%d bp reached %.4f of installations, want %.4f ± 0.01", bp, got, want)
		}
	}
	if Bucket(app, ch, seed, "x") == Bucket(app, ch, "other-seed-for-tests", "x") && Bucket(app, ch, seed, "y") == Bucket(app, ch, "other-seed-for-tests", "y") {
		t.Error("a new seed did not reshuffle cohorts")
	}
}
