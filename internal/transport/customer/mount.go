package customer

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
	"github.com/sohantalukder/patchpilot/internal/domain/billing"
	"github.com/sohantalukder/patchpilot/internal/domain/identity"
	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/ratelimit"
	"github.com/sohantalukder/patchpilot/internal/platform/rpcx"
	"github.com/sohantalukder/patchpilot/internal/transport/status"
	"github.com/sohantalukder/patchpilot/internal/transport/websession"
)

// Rate limits for this surface (plan P2.4). Sign-in and API-token requests
// are keyed by client address before authentication; RPCs by identity after it.
var (
	SignInLimit   = ratelimit.Rule{Name: "customer_sign_in", Limit: 20, Window: time.Minute}
	APITokenLimit = ratelimit.Rule{Name: "customer_api", Limit: 120, Window: time.Minute}
	RPCLimit      = ratelimit.Rule{Name: "customer_rpc", Limit: 300, Window: time.Minute}
	WebhookLimit  = ratelimit.Rule{Name: "customer_webhook", Limit: 600, Window: time.Minute}
)

// Deps is what the customer surface needs.
type Deps struct {
	Health httpx.Health
	Auth   *identity.Service
	Orgs   *tenancy.Service
	// Paddle verifies billing webhooks; nil answers them 503 (billing off).
	Paddle *billing.Paddle
	// PublicOrigin is the customer app origin; every session RPC must carry it as Origin.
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
	// TwoFactor is what the console's Security settings can offer.
	TwoFactor TwoFactorOptions
	// Contact is the public contact form; a nil Service answers 503.
	Contact ContactSetup
}

// TwoFactorOptions describe the IdP's two-factor support (ADR-0003 amendment, P12).
type TwoFactorOptions struct {
	// SetupAvailable: a twoFactorSetup sign-in runs the IdP's authenticator setup.
	SetupAvailable bool
	// ManageURL is the IdP page for changing or removing factors ("" if none).
	ManageURL string
	// RequiredForStepUp: approvals and other step-up actions need a sign-in with a second factor.
	RequiredForStepUp bool
	// EditProfile, ChangeEmail and ChangePassword: the provider can open that form.
	EditProfile, ChangeEmail, ChangePassword bool
}

// Mount registers this surface on r: REST operations from api/customer.v1.yaml
// and the dashboard's Connect RPC services (ADR-0010).
// The binary and the contract test both call it, so they serve the same routes.
func Mount(r chi.Router, d Deps) {
	log := d.Health.Log
	clientIP := func(req *http.Request) string { return ratelimit.ClientIP(req, d.TrustedProxies) }
	r.Use(
		ratelimit.HTTP(d.Limits, SignInLimit, []string{"/v1/auth/"}, clientIP, log),
		ratelimit.HTTP(d.Limits, APITokenLimit, []string{"/v1/organizations/", "/v1/apps", "/v1/token"}, clientIP, log),
		ratelimit.HTTP(d.Limits, WebhookLimit, []string{"/v1/billing/"}, clientIP, log),
		ratelimit.HTTP(d.Limits, clienterrors.Limit, []string{"/v1/client-errors"}, clientIP, log),
	)

	cookie := websession.CustomerCookie
	if d.PlainHTTPCookies {
		cookie = cookie.PlainHTTP()
	}
	web := websession.Surface{Auth: d.Auth, Cookie: cookie, Origin: d.PublicOrigin, Log: log}
	rest := server{
		Handlers: httpx.Handlers{Health: d.Health, Docs: httpx.Docs{Title: "PatchPilot Customer API", Spec: api.Customer}},
		web:      web,
		ops:      d.Ops,
		orgs:     d.Orgs,
		pay:      d.Paddle,
		contact:  d.Contact,
		limits:   d.Limits,
		clientIP: clientIP,
	}
	HandlerWithOptions(rest, ChiServerOptions{BaseRouter: r, ErrorHandlerFunc: httpx.InvalidRequest})

	status.Mount(r, d.Health)

	byIdentity := func(ctx context.Context) string {
		c, _ := websession.CallerFrom(ctx)
		return c.Identity.ID.String()
	}
	opts := append(rpcx.HandlerOptions(), connect.WithInterceptors(web.Interceptor(), rpcx.RateLimit(d.Limits, RPCLimit, byIdentity, log)))
	path, handler := customerv1connect.NewSessionHandler(sessionRPC{web: web, twoFactor: d.TwoFactor}, opts...)
	rpcx.Mount(r, path, handler)
	path, handler = customerv1connect.NewOrganizationsHandler(organizationRPC{orgs: d.Orgs, log: log}, opts...)
	rpcx.Mount(r, path, handler)
	path, handler = customerv1connect.NewApiTokensHandler(apiTokenRPC{orgs: d.Orgs, log: log}, opts...)
	rpcx.Mount(r, path, handler)
	path, handler = customerv1connect.NewAppsHandler(appRPC{orgs: d.Orgs, log: log}, opts...)
	rpcx.Mount(r, path, handler)
	path, handler = customerv1connect.NewDeploymentsHandler(deploymentRPC{orgs: d.Orgs, log: log}, opts...)
	rpcx.Mount(r, path, handler)
	path, handler = customerv1connect.NewDataHandler(dataRPC{orgs: d.Orgs, log: log}, opts...)
	rpcx.Mount(r, path, handler)
	path, handler = customerv1connect.NewAnalyticsHandler(analyticsRPC{orgs: d.Orgs, log: log}, opts...)
	rpcx.Mount(r, path, handler)
	path, handler = customerv1connect.NewBillingHandler(billingRPC{orgs: d.Orgs, log: log}, opts...)
	rpcx.Mount(r, path, handler)
	path, handler = customerv1connect.NewSupportHandler(supportRPC{orgs: d.Orgs, log: log}, opts...)
	rpcx.Mount(r, path, handler)
	path, handler = customerv1connect.NewTicketsHandler(ticketsRPC{orgs: d.Orgs, log: log}, opts...)
	rpcx.Mount(r, path, handler)
	path, handler = customerv1connect.NewExportsHandler(exportRPC{orgs: d.Orgs, log: log}, opts...)
	rpcx.Mount(r, path, handler)
	path, handler = customerv1connect.NewWebhooksHandler(webhooksRPC{orgs: d.Orgs, log: log}, opts...)
	rpcx.Mount(r, path, handler)
	path, handler = customerv1connect.NewEmailAlertsHandler(emailAlertsRPC{orgs: d.Orgs, log: log}, opts...)
	rpcx.Mount(r, path, handler)
	path, handler = customerv1connect.NewStoreHandler(storeRPC{orgs: d.Orgs, log: log}, opts...)
	rpcx.Mount(r, path, handler)
	path, handler = customerv1connect.NewMonitoringHandler(monitoringRPC{orgs: d.Orgs, log: log}, opts...)
	rpcx.Mount(r, path, handler)
}
