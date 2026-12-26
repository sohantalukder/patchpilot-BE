//go:build integration

package integration

import (
	"context"
	"crypto/sha256"
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
	"github.com/sohantalukder/patchpilot/internal/domain/staffroles"
	"github.com/sohantalukder/patchpilot/internal/gen/admin/v1/adminv1connect"
	"github.com/sohantalukder/patchpilot/internal/platform/config"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/notify"
	"github.com/sohantalukder/patchpilot/internal/platform/opslog"
	"github.com/sohantalukder/patchpilot/internal/store/staffstore"
	"github.com/sohantalukder/patchpilot/internal/transport/admin"
)

// The staff app origin and client registered in the local staff realm.
const (
	staffOrigin = "http://127.0.0.1:3001"
	staffApp    = "patchpilot-admin-api"
	staffCB     = staffOrigin + "/api/v1/auth/callback"
)

// staffAccount has a seeded TOTP credential; the realm requires it (acr "mfa").
var staffAccount = account{
	username: "dev-staff", password: "dev-staff-local-dev-only",
	totpSecret: "patchpilot-staff-totp-local-dev-only", totpHash: sha256.New, cookie: "__Host-pp_staff_session",
}

// staffServer serves the real staff surface: pp_admin_api role, real Keycloak
// staff realm, real staff session store. requiredACR is normally "mfa".
func staffServer(t *testing.T, requiredACR string) *httptest.Server {
	t.Helper()
	cfg, err := config.LoadStaffOIDC(func(k string) string {
		return map[string]string{
			"OIDC_ISSUER_URL":    idpURL(t) + "/realms/" + staffRealm,
			"OIDC_CLIENT_ID":     staffApp,
			"OIDC_CLIENT_SECRET": staffApp + "-local-dev-only",
			"OIDC_REDIRECT_URL":  staffCB,
			"PUBLIC_ORIGIN":      staffOrigin,
			"OIDC_REQUIRED_ACR":  requiredACR,
		}[k]
	}, config.Test)
	if err != nil {
		t.Fatal(err)
	}
	p := pool(t, adminURL)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	auth := identity.NewService(staffstore.NewIdentityStore(p), identity.NewOIDCProvider(cfg), identity.StaffTimeouts)
	sink := testSink(t, adminURL, "admin-api")
	log = slog.New(opslog.Tee(log.Handler(), sink, httpx.RequestID))
	r := httpx.NewRouter(log, sink)
	roles := staffroles.NewService(p)
	roles.SetTickets(testStore(t, "pp-admin-api"), notify.Log{Logger: log})
	admin.Mount(r, admin.Deps{Ops: sink, Health: httpx.Health{Log: log, Ready: p}, Auth: auth, Roles: roles, PublicOrigin: staffOrigin, Limits: testLimits(t)})
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv
}

// staffClient calls the staff SessionService like the staff dashboard does.
// cookie is the full "name=value" pair, so tests can send the wrong cookie name.
func staffClient(srv *httptest.Server, origin, cookie string) adminv1connect.SessionClient {
	return adminv1connect.NewSessionClient(srv.Client(), srv.URL, connect.WithProtoJSON(), connect.WithInterceptors(withHeaders(origin, cookie)))
}

func withHeaders(origin, cookie string) connect.UnaryInterceptorFunc {
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if origin != "" {
				req.Header().Set("Origin", origin)
			}
			if cookie != "" {
				req.Header().Set("Cookie", cookie)
			}
			return next(ctx, req)
		}
	}
}
