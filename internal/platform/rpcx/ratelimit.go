package rpcx

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect"

	"github.com/sohantalukder/patchpilot/internal/platform/ratelimit"
)

// RateLimit limits Connect calls keyed by key(ctx), which runs after the
// interceptors listed before it (for example the session check). Over the
// limit: ResourceExhausted. Limiter unavailable: Unavailable (fail closed).
func RateLimit(c ratelimit.Checker, rule ratelimit.Rule, key func(ctx context.Context) string, log *slog.Logger) connect.UnaryInterceptorFunc {
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			d, err := c.Allow(ctx, rule, key(ctx))
			if err != nil {
				log.ErrorContext(ctx, "rate limiter unavailable; refusing", "rule", rule.Name, "error", err)
				return nil, connect.NewError(connect.CodeUnavailable, errors.New("temporarily unavailable; retry later"))
			}
			if !d.Allowed {
				e := connect.NewError(connect.CodeResourceExhausted, errors.New("too many requests; retry later"))
				e.Meta().Set("Retry-After", ratelimit.Seconds(d))
				return nil, e
			}
			return next(ctx, req)
		}
	}
}
