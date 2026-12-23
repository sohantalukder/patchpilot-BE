//go:build integration

package integration

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"

	"connectrpc.com/connect"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/patchpilot/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/platform/ratelimit"
	"github.com/sohantalukder/patchpilot/internal/transport/customer"
)

func TestSignInIsRateLimitedPerClient(t *testing.T) {
	srv := customerServer(t)
	for i := range customer.SignInLimit.Limit {
		if res := get(t, noRedirect, srv.URL+"/v1/auth/login"); res.StatusCode != http.StatusFound {
			t.Fatalf("request %d = %d, want 302", i+1, res.StatusCode)
		}
	}
	res := get(t, noRedirect, srv.URL+"/v1/auth/callback?code=x&state=y")
	if res.StatusCode != http.StatusTooManyRequests || res.Header.Get("Retry-After") == "" {
		t.Fatalf("request over the limit = %d (Retry-After %q), want 429", res.StatusCode, res.Header.Get("Retry-After"))
	}
	if res := get(t, noRedirect, srv.URL+"/readyz"); res.StatusCode != http.StatusOK {
		t.Fatalf("health probes must not be limited: %d", res.StatusCode)
	}
}

func TestRPCsAreRateLimitedPerIdentity(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	busy, calm := newCustomer(t, "busy"), newCustomer(t, "calm")
	c := orgClient(srv, busy)
	for i := range customer.RPCLimit.Limit {
		if _, err := c.ListOrganizations(ctx, req(&customerv1.ListOrganizationsRequest{})); err != nil {
			t.Fatalf("call %d: %v", i+1, err)
		}
	}
	_, err := c.ListOrganizations(ctx, req(&customerv1.ListOrganizationsRequest{}))
	wantCode(t, "call over the limit", err, connect.CodeResourceExhausted)
	if _, err := orgClient(srv, calm).ListOrganizations(ctx, req(&customerv1.ListOrganizationsRequest{})); err != nil {
		t.Fatalf("another identity is not affected: %v", err)
	}
}

// ADR-0006: when the limiter is down, sign-in, token calls and RPCs are
// refused, never let through; health stays up.
func TestRateLimiterOutageFailsClosed(t *testing.T) {
	down, err := ratelimit.Open("redis://127.0.0.1:1/0")
	if err != nil {
		t.Fatal(err)
	}
	srv := customerServerWith(t, down)
	for _, path := range []string{"/v1/auth/login", "/v1/organizations/0193f1c2-0000-7000-8000-000000000000"} {
		if res := get(t, noRedirect, srv.URL+path); res.StatusCode != http.StatusServiceUnavailable {
			t.Errorf("%s with limiter down = %d, want 503", path, res.StatusCode)
		}
	}
	_, err = orgClient(srv, newCustomer(t, "x")).ListOrganizations(context.Background(), req(&customerv1.ListOrganizationsRequest{}))
	wantCode(t, "RPC with limiter down", err, connect.CodeUnavailable)
	if res := get(t, noRedirect, srv.URL+"/readyz"); res.StatusCode != http.StatusOK {
		t.Fatalf("readyz with limiter down = %d, want 200", res.StatusCode)
	}
}

// Recovery: a client over the limit is allowed again in the next window.
func TestRateLimitRecoversInTheNextWindow(t *testing.T) {
	ctx := context.Background()
	l, err := ratelimit.Open(os.Getenv("PP_TEST_VALKEY_URL"))
	if err != nil {
		t.Fatal(err)
	}
	rule := ratelimit.Rule{Name: "recovery_test", Limit: 2, Window: time.Second}
	key := randomSuffix()
	// Start at the beginning of a window so all three calls share it.
	time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(time.Second)) + 10*time.Millisecond)
	var last ratelimit.Decision
	for range 3 {
		if last, err = l.Allow(ctx, rule, key); err != nil {
			t.Fatal(err)
		}
	}
	if last.Allowed || last.RetryAfter <= 0 || last.RetryAfter > time.Second {
		t.Fatalf("third call = %+v, want refused with Retry-After within the window", last)
	}
	time.Sleep(last.RetryAfter + 10*time.Millisecond)
	if d, err := l.Allow(ctx, rule, key); err != nil || !d.Allowed {
		t.Fatalf("after the window: %+v, err %v; want allowed", d, err)
	}
}
