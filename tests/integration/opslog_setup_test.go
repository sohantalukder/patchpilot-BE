//go:build integration

package integration

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/sohantalukder/patchpilot/internal/platform/opslog"
)

// testSink keeps full request logs, app logs and crashes for a test server,
// written as that service's database role, flushed when the test ends.
func testSink(t *testing.T, env, service string) *opslog.Sink {
	t.Helper()
	s := opslog.New(pool(t, env), service, true, os.Stderr)
	_ = s.Start(context.Background())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = s.Stop(ctx)
	})
	return s
}
