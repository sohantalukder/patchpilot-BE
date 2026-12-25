package admin

import (
	"net/http"

	"github.com/sohantalukder/patchpilot/internal/platform/opslog"
	"github.com/sohantalukder/patchpilot/internal/transport/clienterrors"

	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/transport/websession"
)

// server implements the generated ServerInterface: shared health and docs
// operations plus the staff sign-in redirects.
type server struct {
	httpx.Handlers
	web websession.Surface
	ops *opslog.Sink
}

var _ ServerInterface = server{}

// ReportClientError keeps a staff console error report (ADR-0022).
func (s server) ReportClientError(w http.ResponseWriter, r *http.Request) {
	clienterrors.Handle(w, r, s.ops, s.web.Origin)
}
