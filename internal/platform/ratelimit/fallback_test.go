package ratelimit

import (
	"context"
	"testing"
	"time"
)

type downChecker struct{}

func (downChecker) Allow(context.Context, Rule, string) (Decision, error) {
	return Decision{}, ErrUnavailable
}

func TestFallbackUsesAHalvedLocalLimitWhenPrimaryIsDown(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	local := NewLocal()
	local.now = func() time.Time { return now }
	fell := 0
	f := Fallback{Primary: downChecker{}, Local: local, Fell: func() { fell++ }}
	rule := Rule{Name: "check", Limit: 10, Window: time.Minute}
	for i := range 5 {
		if d, err := f.Allow(context.Background(), rule, "install-1"); err != nil || !d.Allowed {
			t.Fatalf("request %d refused: %+v %v", i+1, d, err)
		}
	}
	if d, _ := f.Allow(context.Background(), rule, "install-1"); d.Allowed || d.RetryAfter <= 0 {
		t.Fatalf("6th request = %+v, want refused with a retry time (local limit is half of 10)", d)
	}
	if fell != 6 {
		t.Fatalf("Fell called %d times, want 6", fell)
	}
	if d, _ := f.Allow(context.Background(), rule, "install-2"); !d.Allowed {
		t.Fatal("another key shares the window")
	}
	now = now.Add(time.Minute)
	if d, _ := f.Allow(context.Background(), rule, "install-1"); !d.Allowed {
		t.Fatal("the window did not reset")
	}
}
