package admin

import (
	"connectrpc.com/connect"
	"github.com/go-chi/chi/v5"

	"github.com/sohantalukder/patchpilot/api"
	"github.com/sohantalukder/patchpilot/internal/domain/identity"
	"github.com/sohantalukder/patchpilot/internal/domain/staffroles"
	"github.com/sohantalukder/patchpilot/internal/gen/patchpilot/admin/v1/adminv1connect"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/rpcx"
	"github.com/sohantalukder/patchpilot/internal/transport/status"
	"github.com/sohantalukder/patchpilot/internal/transport/websession"
)

// Deps is what the staff surface needs.
type Deps struct {
	Health httpx.Health
	// Auth must be the staff identity service: staff store, staff realm, required ACR.
	Auth *identity.Service
	// Roles reads and changes staff roles.
	Roles *staffroles.Service
	// PublicOrigin is the staff app origin; every session RPC must carry it as Origin.
	PublicOrigin string
}

// Mount registers this surface on r: REST operations from api/admin.v1.yaml and the dashboard's Connect RPC services (ADR-0010).
// The binary and the contract test both call it, so they serve the same routes.
func Mount(r chi.Router, d Deps) {
	web := websession.Surface{Auth: d.Auth, Cookie: websession.StaffCookie, Origin: d.PublicOrigin, Log: d.Health.Log}
	rest := server{
		Handlers: httpx.Handlers{Health: d.Health, Docs: httpx.Docs{Title: "PatchPilot Staff Admin API", Spec: api.Admin}},
		web:      web,
	}
	HandlerWithOptions(rest, ChiServerOptions{BaseRouter: r, ErrorHandlerFunc: httpx.InvalidRequest})

	status.Mount(r, d.Health)

	opts := append(rpcx.HandlerOptions(), connect.WithInterceptors(web.Interceptor()))
	path, handler := adminv1connect.NewSessionServiceHandler(sessionRPC{web: web, roles: d.Roles}, opts...)
	rpcx.Mount(r, path, handler)
	path, handler = adminv1connect.NewStaffServiceHandler(staffRPC{roles: d.Roles, log: d.Health.Log}, opts...)
	rpcx.Mount(r, path, handler)
}
