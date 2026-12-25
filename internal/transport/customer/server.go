package customer

import (
	"github.com/sohantalukder/patchpilot/internal/domain/billing"
	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/transport/websession"
)

// server implements the generated ServerInterface: shared health and docs
// operations, the customer sign-in redirects and the API-token REST operations.
type server struct {
	httpx.Handlers
	web  websession.Surface
	orgs *tenancy.Service
	pay  *billing.Paddle
}

var _ ServerInterface = server{}
