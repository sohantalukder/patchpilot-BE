package admin

import (
	"github.com/sohantalukder/patchpilot/internal/platform/opslog"
	"github.com/sohantalukder/patchpilot/internal/transport/clienterrors"

	"context"
	"net/http"
	"net/netip"
	"time"

	"connectrpc.com/connect"
	"github.com/go-chi/chi/v5"

	"github.com/sohantalukder/patchpilot/api"
	"github.com/sohantalukder/patchpilot/internal/domain/identity"
	"github.com/sohantalukder/patchpilot/internal/domain/staffroles"
	"github.com/sohantalukder/patchpilot/internal/gen/admin/v1/adminv1connect"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/ratelimit"
	"github.com/sohantalukder/patchpilot/internal/platform/rpcx"
	"github.com/sohantalukder/patchpilot/internal/transport/status"
	"github.com/sohantalukder/patchpilot/internal/transport/websession"
)

// Rate limits for this surface (plan P2.4): sign-in keyed by client address,
// RPCs by staff identity.
var (
	SignInLimit = ratelimit.Rule{Name: "staff_sign_in", Limit: 10, Window: time.Minute}
	RPCLimit    = ratelimit.Rule{Name: "staff_rpc", Limit: 120, Window: time.Minute}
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
	// Limits counts requests; when it cannot answer, requests are refused.
	Limits ratelimit.Checker
	// Ops keeps the web apps' error reports (ADR-0022); nil drops them.
	Ops *opslog.Sink
	// TrustedProxies may set X-Forwarded-For for the client address.
	TrustedProxies []netip.Prefix
	// PlainHTTPCookies drops the __Host- prefix and Secure flag from the
	// session cookie, for a dashboard on http:// in local development only.
	PlainHTTPCookies bool
}

// Mount registers this surface on r: REST operations from api/admin.v1.yaml and the dashboard's Connect RPC services (ADR-0010).
// The binary and the contract test both call it, so they serve the same routes.
func Mount(r chi.Router, d Deps) {
	clientIP := func(req *http.Request) string { return ratelimit.ClientIP(req, d.TrustedProxies) }
	r.Use(ratelimit.HTTP(d.Limits, SignInLimit, []string{"/v1/auth/"}, clientIP, d.Health.Log),
		ratelimit.HTTP(d.Limits, clienterrors.Limit, []string{"/v1/client-errors"}, clientIP, d.Health.Log))

	cookie := websession.StaffCookie
	if d.PlainHTTPCookies {
		cookie = cookie.PlainHTTP()
	}
	web := websession.Surface{Auth: d.Auth, Cookie: cookie, Origin: d.PublicOrigin, Log: d.Health.Log}
	rest := server{
		Handlers: httpx.Handlers{Health: d.Health, Docs: httpx.Docs{Title: "PatchPilot Staff Admin API", Spec: api.Admin}},
		web:      web,
		ops:      d.Ops,
	}
	HandlerWithOptions(rest, ChiServerOptions{BaseRouter: r, ErrorHandlerFunc: httpx.InvalidRequest})

	status.Mount(r, d.Health)

	byIdentity := func(ctx context.Context) string {
		c, _ := websession.CallerFrom(ctx)
		return c.Identity.ID.String()
	}
	opts := append(rpcx.HandlerOptions(), connect.WithInterceptors(web.Interceptor(), rpcx.RateLimit(d.Limits, RPCLimit, byIdentity, d.Health.Log)))
	path, handler := adminv1connect.NewSessionHandler(sessionRPC{web: web, roles: d.Roles}, opts...)
	rpcx.Mount(r, path, handler)
	path, handler = adminv1connect.NewStaffHandler(staffRPC{roles: d.Roles, log: d.Health.Log}, opts...)
	rpcx.Mount(r, path, handler)
	path, handler = adminv1connect.NewOperationsHandler(operationsRPC{roles: d.Roles, log: d.Health.Log}, opts...)
	rpcx.Mount(r, path, handler)
	path, handler = adminv1connect.NewFinanceHandler(financeRPC{roles: d.Roles, log: d.Health.Log}, opts...)
	rpcx.Mount(r, path, handler)
	path, handler = adminv1connect.NewSupportHandler(supportRPC{roles: d.Roles, log: d.Health.Log}, opts...)
	rpcx.Mount(r, path, handler)
	path, handler = adminv1connect.NewIncidentsHandler(incidentsRPC{roles: d.Roles, log: d.Health.Log}, opts...)
	rpcx.Mount(r, path, handler)
	path, handler = adminv1connect.NewAuditHandler(auditRPC{roles: d.Roles, log: d.Health.Log}, opts...)
	rpcx.Mount(r, path, handler)
	path, handler = adminv1connect.NewJobsHandler(jobsRPC{roles: d.Roles, log: d.Health.Log}, opts...)
	rpcx.Mount(r, path, handler)
	path, handler = adminv1connect.NewDebugHandler(debugRPC{roles: d.Roles, log: d.Health.Log}, opts...)
	rpcx.Mount(r, path, handler)
	path, handler = adminv1connect.NewTicketsHandler(ticketsRPC{roles: d.Roles, log: d.Health.Log}, opts...)
	rpcx.Mount(r, path, handler)
	path, handler = adminv1connect.NewContactRequestsHandler(contactRPC{roles: d.Roles, log: d.Health.Log}, opts...)
	rpcx.Mount(r, path, handler)
}
