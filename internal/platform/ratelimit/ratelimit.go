// Package ratelimit counts requests per key in fixed windows stored in Valkey
// (ADR-0006). It fails closed: when Valkey cannot answer, the request is
// refused, never allowed. Keys are hashed, so client IPs and token IDs are not
// stored in Valkey.
package ratelimit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// Rule is a limit of Limit requests per Window, counted separately per key.
type Rule struct {
	Name   string
	Limit  int64
	Window time.Duration
}

// Decision is the outcome of one counted request.
type Decision struct {
	Allowed    bool
	RetryAfter time.Duration // until the window resets; meaningful when not allowed
}

// ErrUnavailable means the limiter could not decide; callers refuse the request.
var ErrUnavailable = errors.New("rate limiter unavailable")

// Checker decides whether a request may proceed. Limiter is the real one.
type Checker interface {
	Allow(ctx context.Context, rule Rule, key string) (Decision, error)
}

// Limiter is a Checker backed by Valkey or Redis.
type Limiter struct {
	rdb *redis.Client
	now func() time.Time
}

// New uses rdb; it makes no network call until the first Allow.
func New(rdb *redis.Client) *Limiter { return &Limiter{rdb: rdb, now: time.Now} }

// Allow counts one request for key under rule.
func (l *Limiter) Allow(ctx context.Context, rule Rule, key string) (Decision, error) {
	now := l.now()
	window := now.UnixNano() / int64(rule.Window)
	sum := sha256.Sum256([]byte(key))
	k := fmt.Sprintf("rl:%s:%s:%d", rule.Name, hex.EncodeToString(sum[:16]), window)

	ctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	pipe := l.rdb.TxPipeline()
	count := pipe.Incr(ctx, k)
	pipe.Expire(ctx, k, 2*rule.Window)
	if _, err := pipe.Exec(ctx); err != nil {
		return Decision{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	reset := time.Unix(0, (window+1)*int64(rule.Window))
	return Decision{Allowed: count.Val() <= rule.Limit, RetryAfter: reset.Sub(now)}, nil
}

// Open parses a redis:// or rediss:// URL into a Limiter; it does not connect.
func Open(rawURL string) (*Limiter, error) {
	opts, err := redis.ParseURL(rawURL)
	if err != nil {
		return nil, errors.New("invalid VALKEY_URL")
	}
	opts.DialTimeout, opts.ReadTimeout, opts.WriteTimeout = time.Second, 500*time.Millisecond, 500*time.Millisecond
	return New(redis.NewClient(opts)), nil
}
