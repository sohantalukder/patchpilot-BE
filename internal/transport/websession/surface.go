// Package websession is the browser sign-in transport shared by the customer
// and staff dashboards: the OIDC redirect handlers, the session cookie and the
// guard on session RPCs. Each surface supplies its own identity.Service, cookie
// and app origin, so the code is shared but no session or credential is
// (ADR-0003).
package websession

import (
	"log/slog"
	"net/http"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
)

// Surface is one dashboard's browser sign-in.
type Surface struct {
	Auth *identity.Service
	// Cookie is the surface's own session cookie.
	Cookie Cookie
	// Origin is the dashboard origin; every session RPC must carry it.
	Origin string
	Log    *slog.Logger
}

// CustomerCookie and StaffCookie differ in name, so a browser that holds both
// never sends one surface's token to the other, and in SameSite (ADR-0003).
var (
	CustomerCookie = Cookie{Name: "__Host-pp_session", SameSite: http.SameSiteLaxMode}
	StaffCookie    = Cookie{Name: "__Host-pp_staff_session", SameSite: http.SameSiteStrictMode}
)
