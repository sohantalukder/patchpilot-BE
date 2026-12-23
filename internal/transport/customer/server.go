package customer

import (
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/transport/websession"
)

// server implements the generated ServerInterface: shared health and docs
// operations plus the customer sign-in redirects.
type server struct {
	httpx.Handlers
	web websession.Surface
}

var _ ServerInterface = server{}
