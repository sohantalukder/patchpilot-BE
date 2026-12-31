// Command customer-api: Customer API, REST for the CLI and CI, Connect RPC for the customer dashboard (ADR-0010).
package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"github.com/sohantalukder/patchpilot/internal/domain/billing"
	"github.com/sohantalukder/patchpilot/internal/domain/contact/intake"
	"github.com/sohantalukder/patchpilot/internal/domain/identity"
	"github.com/sohantalukder/patchpilot/internal/domain/storerelease"
	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	"github.com/sohantalukder/patchpilot/internal/domain/webhooks"
	"github.com/sohantalukder/patchpilot/internal/platform/config"
	"github.com/sohantalukder/patchpilot/internal/platform/jobs"
	"github.com/sohantalukder/patchpilot/internal/platform/notify"
	"github.com/sohantalukder/patchpilot/internal/platform/objstore"
	"github.com/sohantalukder/patchpilot/internal/platform/ratelimit"
	"github.com/sohantalukder/patchpilot/internal/platform/sealing"
	"github.com/sohantalukder/patchpilot/internal/platform/service"
	"github.com/sohantalukder/patchpilot/internal/store/authstore"
	"github.com/sohantalukder/patchpilot/internal/transport/customer"
)

func main() {
	service.Main("customer-api", config.Spec{DefaultHTTPAddr: "127.0.0.1:8080", DatabaseURLVar: "DATABASE_URL"}, mount)
}

// mount wires customer sign-in (P2.1), organizations (P2.3), artifact uploads (P4.1) and billing (P8) to the customer surface.
func mount(r chi.Router, rt service.Runtime) error {
	oidcCfg, err := config.LoadCustomerOIDC(rt.Getenv, rt.Config.Env)
	if err != nil {
		return fmt.Errorf("invalid sign-in configuration: %w", err)
	}
	identities := authstore.NewIdentityStore(rt.Pool)
	idp := identity.NewOIDCProvider(oidcCfg)
	auth := identity.NewService(identities, idp, identity.CustomerTimeouts)
	auth.SetStepUpNeedsSecondFactor(oidcCfg.StepUpRequiresTwoFactor)
	if oidcCfg.ProfileAPIURL != "" {
		sealer, err := sealing.New(oidcCfg.TokenKey, "patchpilot idp refresh token v1", oidcCfg.TokenKeyPrevious)
		if err != nil {
			return fmt.Errorf("invalid sign-in configuration: OIDC_PROFILE_API_URL needs IDP_TOKEN_KEY: %w", err)
		}
		auth.EnableProfileEditing(identity.ProfileEditing{Provider: idp, Store: identities, Sealer: sealer})
	}
	mailer, err := notify.LoadSMTP(rt.Getenv, rt.Config.Env.LocalOnly())
	if err != nil {
		return fmt.Errorf("invalid mail configuration: %w", err)
	}
	if oidcCfg.EmailCodeRequired {
		if mailer == nil {
			return errors.New("invalid mail configuration: EMAIL_CODE_REQUIRED needs SMTP_URL and MAIL_FROM")
		}
		auth.RequireEmailCodes(identity.EmailCodes{Store: identities, Sender: mailer})
	}
	valkey, err := config.LoadValkey(rt.Getenv, rt.Config.Env)
	if err != nil {
		return fmt.Errorf("invalid rate-limit configuration: %w", err)
	}
	limits, err := ratelimit.Open(valkey.URL)
	if err != nil {
		return err
	}
	storage, err := config.LoadStorage(rt.Getenv, rt.Config.Env, true, false)
	if err != nil {
		return fmt.Errorf("invalid storage configuration: %w", err)
	}
	// Optional: ticket attachment downloads (tickets/ prefix only, ADR-0023).
	storage.VerifiedBucket = rt.Getenv("S3_VERIFIED_BUCKET")
	inserter, err := jobs.Inserter(rt.Pool)
	if err != nil {
		return err
	}
	pay, err := billing.Open(rt.Getenv, rt.Config.Env)
	if err != nil {
		return err
	}
	orgs := tenancy.NewService(rt.Pool, objstore.Open(storage), inserter, pay)
	orgs.SetMailer(notify.Log{Logger: rt.Health.Log})
	// Optional: screenshots in the console, with a credential that can only read attachments/ (ADR-0036 §20).
	if rt.Getenv("S3_MONITOR_BUCKET") != "" {
		mon, err := config.LoadMonitorStorage(rt.Getenv, rt.Config.Env)
		if err != nil {
			return fmt.Errorf("invalid monitoring storage configuration: %w", err)
		}
		orgs.SetMonitorStore(objstore.Open(mon))
	}
	hooks, err := config.LoadWebhooks(rt.Getenv, rt.Config.Env)
	if err != nil {
		return fmt.Errorf("invalid webhook configuration: %w", err)
	}
	if hooks.Enabled {
		secrets, err := webhooks.NewSealer(hooks.SecretKey, hooks.PreviousKey)
		if err != nil {
			return err
		}
		orgs.SetWebhooks(secrets, webhooks.Guard{AllowLoopback: hooks.AllowLoopback})
	}
	stores, err := config.LoadStore(rt.Getenv, rt.Config.Env)
	if err != nil {
		return fmt.Errorf("invalid store configuration: %w", err)
	}
	if stores.Enabled {
		keys, err := storerelease.NewSealer(stores.CredentialKey, stores.PreviousKey)
		if err != nil {
			return err
		}
		orgs.SetStoreKeys(keys)
	}
	form, err := openContact(rt, mailer, inserter)
	if err != nil {
		return err
	}
	customer.Mount(r, customer.Deps{Ops: rt.Ops, Contact: form,
		Health: rt.Health, Auth: auth, Orgs: orgs, Paddle: pay, PublicOrigin: oidcCfg.PublicOrigin,
		Limits: limits, TrustedProxies: valkey.TrustedProxies,
		// Safari refuses Secure cookies on http://127.0.0.1; only local development serves the dashboard over http.
		PlainHTTPCookies: rt.Config.Env == config.Development && strings.HasPrefix(oidcCfg.PublicOrigin, "http://"),
		TwoFactor: customer.TwoFactorOptions{
			SetupAvailable: len(oidcCfg.TwoFactorSetupParams) > 0 || oidcCfg.StepUpACR != "", ManageURL: oidcCfg.AccountSecurityURL, RequiredForStepUp: oidcCfg.StepUpRequiresTwoFactor,
			EditProfile: oidcCfg.AccountActions["profile"] != nil, ChangeEmail: oidcCfg.AccountActions["email"] != nil, ChangePassword: oidcCfg.AccountActions["password"] != nil,
		},
	})
	return nil
}

// openContact reads the contact form settings (ADR-0033). Without
// PUBLIC_SITE_ORIGIN, CONTACT_IP_HASH_KEY or a mail server the form answers 503.
func openContact(rt service.Runtime, mailer *notify.SMTP, jobs *river.Client[pgx.Tx]) (customer.ContactSetup, error) {
	cfg, err := config.LoadContact(rt.Getenv, rt.Config.Env)
	if err != nil {
		return customer.ContactSetup{}, fmt.Errorf("invalid contact configuration: %w", err)
	}
	form := customer.ContactSetup{SiteOrigin: cfg.SiteOrigin}
	if cfg.Enabled && mailer != nil {
		form.Service = intake.NewService(rt.Pool, jobs, cfg.IPHashKey)
	}
	return form, nil
}
