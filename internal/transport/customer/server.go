package customer

import (
	"github.com/sohantalukder/patchpilot/internal/domain/identity"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

// server implements the generated ServerInterface: shared health and docs
// operations plus the customer-only sign-in redirects.
type server struct {
	httpx.Handlers
	auth *identity.Service
}

var _ ServerInterface = server{}
