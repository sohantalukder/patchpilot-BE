package ratelimit

import (
	"context"
	"sync"
	"time"
)

// Fallback asks Primary and, when it can't answer, a per-process Local
// limiter with half the limit. Only the public delivery API uses it: refusing
// every device during a Valkey outage is worse than serving a little more
// (ADR-0006). Everything else fails closed.
type Fallback struct {
	Primary Checker
	Local   *Local
	// Fell, when set, is called each time Primary fails, so the outage shows
	// in metrics even though requests keep being served.
	Fell func()
}

// Allow implements Checker.
func (f Fallback) Allow(ctx context.Context, rule Rule, key string) (Decision, error) {
	d, err := f.Primary.Allow(ctx, rule, key)
	if err == nil {
		return d, nil
	}
	if f.Fell != nil {
		f.Fell()
	}
	rule.Limit = max(1, rule.Limit/2)
	return f.Local.Allow(ctx, rule, key)
}

// Local is an in-process fixed-window limiter.
type Local struct {
	mu      sync.Mutex
	windows map[string]localWindow
	now     func() time.Time
}

type localWindow struct {
	start time.Time
	count int64
}

// localMaxKeys bounds memory: past it, all windows start over.
const localMaxKeys = 100_000

// NewLocal returns an empty Local limiter.
func NewLocal() *Local { return &Local{windows: map[string]localWindow{}, now: time.Now} }

// Allow implements Checker; it never fails.
func (l *Local) Allow(_ context.Context, rule Rule, key string) (Decision, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	k := rule.Name + ":" + key
	w, ok := l.windows[k]
	if !ok || now.Sub(w.start) >= rule.Window {
		if len(l.windows) >= localMaxKeys {
			l.windows = map[string]localWindow{}
		}
		w = localWindow{start: now}
	}
	w.count++
	l.windows[k] = w
	if w.count > rule.Limit {
		return Decision{Allowed: false, RetryAfter: rule.Window - now.Sub(w.start)}, nil
	}
	return Decision{Allowed: true}, nil
}
