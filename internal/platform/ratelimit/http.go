package ratelimit

import (
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

// HTTP limits requests whose path starts with one of prefixes, keyed by key(r).
// Over the limit: 429 with Retry-After. Limiter unavailable: 503 (fail closed).
func HTTP(c Checker, rule Rule, prefixes []string, key func(*http.Request) string, log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !hasPrefix(r.URL.Path, prefixes) {
				next.ServeHTTP(w, r)
				return
			}
			d, err := c.Allow(r.Context(), rule, key(r))
			if err != nil {
				log.ErrorContext(r.Context(), "rate limiter unavailable; refusing", "rule", rule.Name, "error", err)
				w.Header().Set("Retry-After", "5")
				httpx.WriteProblem(w, r, http.StatusServiceUnavailable, "unavailable", "Temporarily unavailable. Retry later.")
				return
			}
			if !d.Allowed {
				w.Header().Set("Retry-After", Seconds(d))
				httpx.WriteProblem(w, r, http.StatusTooManyRequests, "rate_limited", "Too many requests. Retry later.")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Seconds is a decision's Retry-After value in whole seconds.
func Seconds(d Decision) string {
	return strconv.Itoa(int(math.Ceil(d.RetryAfter.Seconds())))
}

func hasPrefix(p string, prefixes []string) bool {
	for _, x := range prefixes {
		if strings.HasPrefix(p, x) {
			return true
		}
	}
	return false
}
