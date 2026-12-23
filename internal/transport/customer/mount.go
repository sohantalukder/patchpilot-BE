package customer

import (
	"connectrpc.com/connect"
	"github.com/go-chi/chi/v5"

	"github.com/sohantalukder/patchpilot/api"
	"github.com/sohantalukder/patchpilot/internal/domain/identity"
	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	"github.com/sohantalukder/patchpilot/internal/gen/patchpilot/customer/v1/customerv1connect"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/rpcx"
	"github.com/sohantalukder/patchpilot/internal/transport/status"
	"github.com/sohantalukder/patchpilot/internal/transport/websession"
)

// Deps is what the customer surface needs.
type Deps struct {
	Health httpx.Health
	Auth   *identity.Service
	Orgs   *tenancy.Service
	// PublicOrigin is the customer app origin; every session RPC must carry it as Origin.
	PublicOrigin string
}

// Mount registers this surface on r: REST operations from api/customer.v1.yaml
// and the dashboard's Connect RPC services (ADR-0010).
// The binary and the contract test both call it, so they serve the same routes.
func Mount(r chi.Router, d Deps) {
	web := websession.Surface{Auth: d.Auth, Cookie: websession.CustomerCookie, Origin: d.PublicOrigin, Log: d.Health.Log}
	rest := server{
		Handlers: httpx.Handlers{Health: d.Health, Docs: httpx.Docs{Title: "PatchPilot Customer API", Spec: api.Customer}},
		web:      web,
	}
	HandlerWithOptions(rest, ChiServerOptions{BaseRouter: r, ErrorHandlerFunc: httpx.InvalidRequest})

	status.Mount(r, d.Health)

	opts := append(rpcx.HandlerOptions(), connect.WithInterceptors(web.Interceptor()))
	path, handler := customerv1connect.NewSessionServiceHandler(sessionRPC{web: web}, opts...)
	rpcx.Mount(r, path, handler)
	path, handler = customerv1connect.NewOrganizationServiceHandler(organizationRPC{orgs: d.Orgs, log: d.Health.Log}, opts...)
	rpcx.Mount(r, path, handler)
}
