// Command admin-api: Private staff API, Connect RPC for the staff dashboard plus REST health, docs and staff sign-in (ADR-0010).
package main

import (
	"fmt"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/sohantalukder/patchpilot/internal/domain/identity"
	"github.com/sohantalukder/patchpilot/internal/domain/staffroles"
	"github.com/sohantalukder/patchpilot/internal/platform/config"
	"github.com/sohantalukder/patchpilot/internal/platform/notify"
	"github.com/sohantalukder/patchpilot/internal/platform/objstore"
	"github.com/sohantalukder/patchpilot/internal/platform/ratelimit"
	"github.com/sohantalukder/patchpilot/internal/platform/service"
	"github.com/sohantalukder/patchpilot/internal/store/staffstore"
	"github.com/sohantalukder/patchpilot/internal/transport/admin"
)

func main() {
	service.Main("admin-api", config.Spec{DefaultHTTPAddr: "127.0.0.1:8081", DatabaseURLVar: "DATABASE_URL"}, mount)
}

// mount wires staff sign-in (P2.2) and staff roles (P2.3) to the staff surface.
func mount(r chi.Router, rt service.Runtime) error {
	oidcCfg, err := config.LoadStaffOIDC(rt.Getenv, rt.Config.Env)
	if err != nil {
		return fmt.Errorf("invalid staff sign-in configuration: %w", err)
	}
	auth := identity.NewService(staffstore.NewIdentityStore(rt.Pool), identity.NewOIDCProvider(oidcCfg), identity.StaffTimeouts)
	valkey, err := config.LoadValkey(rt.Getenv, rt.Config.Env)
	if err != nil {
		return fmt.Errorf("invalid rate-limit configuration: %w", err)
	}
	limits, err := ratelimit.Open(valkey.URL)
	if err != nil {
		return err
	}
	roles := staffroles.NewService(rt.Pool)
	var files *objstore.Store
	// Optional: ticket attachment downloads with admin-api's own storage
	// credential, which may read only tickets/ in the verified bucket (ADR-0023).
	if rt.Getenv("S3_ENDPOINT") != "" {
		storage, err := config.LoadStorage(rt.Getenv, rt.Config.Env, false, true)
		if err != nil {
			return fmt.Errorf("invalid storage configuration: %w", err)
		}
		files = objstore.Open(storage)
	}
	roles.SetTickets(files, notify.Log{Logger: rt.Health.Log})
	admin.Mount(r, admin.Deps{Ops: rt.Ops,
		Health: rt.Health, Auth: auth, Roles: roles, PublicOrigin: oidcCfg.PublicOrigin,
		Limits: limits, TrustedProxies: valkey.TrustedProxies,
		// Safari refuses Secure cookies on http://127.0.0.1; only local development serves the dashboard over http.
		PlainHTTPCookies: rt.Config.Env == config.Development && strings.HasPrefix(oidcCfg.PublicOrigin, "http://"),
	})
	return nil
}
