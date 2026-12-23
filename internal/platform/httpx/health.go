package httpx

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"
)

// Pinger reports whether a dependency needed for readiness is reachable.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Health serves the liveness and readiness operations every API contract
// declares (operationIds getHealthz and getReadyz), so it satisfies each
// surface's generated ServerInterface.
type Health struct {
	Log   *slog.Logger
	Ready Pinger
}

// GetHealthz reports that the process is running.
func (h Health) GetHealthz(w http.ResponseWriter, _ *http.Request) {
	writeStatus(w, http.StatusOK, "ok")
}

// GetReadyz reports whether dependencies are reachable, without details.
func (h Health) GetReadyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := h.Ready.Ping(ctx); err != nil {
		h.Log.WarnContext(r.Context(), "readiness check failed", "error", err)
		WriteProblem(w, r, http.StatusServiceUnavailable, "not_ready", "")
		return
	}
	writeStatus(w, http.StatusOK, "ready")
}

func writeStatus(w http.ResponseWriter, status int, s string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": s})
}
