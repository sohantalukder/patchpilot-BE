package customer

import (
	"net/http"

	"github.com/sohantalukder/patchpilot/internal/platform/opslog"
	"github.com/sohantalukder/patchpilot/internal/transport/clienterrors"

	"github.com/sohantalukder/patchpilot/internal/domain/billing"
	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/ratelimit"
	"github.com/sohantalukder/patchpilot/internal/transport/websession"
)

// server implements the generated ServerInterface: shared health and docs
// operations, the customer sign-in redirects and the API-token REST operations.
type server struct {
	httpx.Handlers
	web  websession.Surface
	orgs *tenancy.Service
	pay  *billing.Paddle
	ops  *opslog.Sink
	// contact is the public contact form (ADR-0033); limits and clientIP rate-limit it.
	contact  ContactSetup
	limits   ratelimit.Checker
	clientIP func(*http.Request) string
}

var _ ServerInterface = server{}

// ReportClientError keeps a customer console or public site error report (ADR-0022).
func (s server) ReportClientError(w http.ResponseWriter, r *http.Request) {
	clienterrors.Handle(w, r, s.ops, s.web.Origin)
}
