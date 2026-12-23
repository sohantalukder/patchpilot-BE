package status

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"

	"github.com/sohantalukder/patchpilot/internal/gen/patchpilot/common/v1/commonv1connect"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

type stubPinger struct{ err error }

func (p stubPinger) Ping(context.Context) error { return p.err }

// newServer serves StatusService behind the same baseline router the binaries use.
func newServer(t *testing.T, ready httpx.Pinger) *httptest.Server {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	r := httpx.NewRouter(log)
	Mount(r, httpx.Health{Log: log, Ready: ready})
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv
}

func newClient(srv *httptest.Server, opts ...connect.ClientOption) commonv1connect.StatusServiceClient {
	return commonv1connect.NewStatusServiceClient(srv.Client(), srv.URL, append([]connect.ClientOption{connect.WithProtoJSON()}, opts...)...)
}
