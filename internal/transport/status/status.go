// Package status implements patchpilot.common.v1.StatusService over Connect RPC
// for the dashboard-facing APIs. The delivery API never mounts it (ADR-0010).
package status

import (
	"context"
	"log/slog"
	"time"

	"connectrpc.com/connect"
	"github.com/go-chi/chi/v5"

	commonv1 "github.com/sohantalukder/patchpilot/internal/gen/patchpilot/common/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/patchpilot/common/v1/commonv1connect"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/rpcx"
)

// Server reports readiness from the same dependency check as /readyz.
type Server struct {
	Ready httpx.Pinger
	Log   *slog.Logger
}

var _ commonv1connect.StatusServiceHandler = Server{}

// GetStatus returns ready=false, never an internal error message, when a
// dependency is unreachable.
func (s Server) GetStatus(ctx context.Context, _ *connect.Request[commonv1.GetStatusRequest]) (*connect.Response[commonv1.GetStatusResponse], error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	ready := true
	if err := s.Ready.Ping(ctx); err != nil {
		s.Log.WarnContext(ctx, "status check failed", "error", err)
		ready = false
	}
	return connect.NewResponse(&commonv1.GetStatusResponse{Ready: ready}), nil
}

// Mount registers StatusService on r.
func Mount(r chi.Router, h httpx.Health) {
	path, handler := commonv1connect.NewStatusServiceHandler(Server{Ready: h.Ready, Log: h.Log}, rpcx.HandlerOptions()...)
	rpcx.Mount(r, path, handler)
}
