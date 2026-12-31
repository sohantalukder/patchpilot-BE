// Command worker: background jobs on River (ADR-0006): artifact verification
// and upload expiry (ADR-0013), telemetry rollups, guardrails and retention
// (ADR-0017), the usage ledger, billing events and reconciliation (ADR-0019),
// alert webhooks and emails (ADR-0026), store release syncs and actions (ADR-0031).
// Private health endpoints only.
package main

import (
	"context"
	"fmt"

	"github.com/go-chi/chi/v5"

	"github.com/sohantalukder/patchpilot/internal/domain/billing"
	"github.com/sohantalukder/patchpilot/internal/domain/storerelease"
	"github.com/sohantalukder/patchpilot/internal/domain/webhooks"
	"github.com/sohantalukder/patchpilot/internal/platform/config"
	"github.com/sohantalukder/patchpilot/internal/platform/jobs"
	"github.com/sohantalukder/patchpilot/internal/platform/notify"
	"github.com/sohantalukder/patchpilot/internal/platform/objstore"
	"github.com/sohantalukder/patchpilot/internal/platform/service"
	"github.com/sohantalukder/patchpilot/internal/worker"
)

func main() {
	service.Main("worker", config.Spec{DefaultHTTPAddr: "127.0.0.1:8083", DatabaseURLVar: "DATABASE_URL"},
		func(r chi.Router, rt service.Runtime) error {
			r.Get("/healthz", rt.Health.GetHealthz)
			r.Get("/readyz", rt.Health.GetReadyz)
			storage, err := config.LoadStorage(rt.Getenv, rt.Config.Env, true, true)
			if err != nil {
				return fmt.Errorf("invalid storage configuration: %w", err)
			}
			pay, err := billing.Open(rt.Getenv, rt.Config.Env)
			if err != nil {
				return err
			}
			hooks, err := openWebhooks(rt)
			if err != nil {
				return err
			}
			stores, err := openStore(rt)
			if err != nil {
				return err
			}
			alerts, err := openEmailAlerts(rt)
			if err != nil {
				return err
			}
			mail, err := openContactMail(rt)
			if err != nil {
				return err
			}
			monitorStorage, err := config.LoadMonitorStorage(rt.Getenv, rt.Config.Env)
			if err != nil {
				return err
			}
			client, err := worker.New(rt.Pool, objstore.Open(storage), objstore.Open(monitorStorage), pay, hooks, alerts, mail, stores, rt.Log, rt.Ops)
			if err != nil {
				return err
			}
			// Shutdown goes through Stop, which lets running jobs finish; the
			// signal context would cancel them instead.
			rt.Background(func(ctx context.Context) error { return client.Start(context.WithoutCancel(ctx)) }, client.Stop)
			rt.Metrics.Registry.MustRegister(jobs.QueueCollector(rt.Pool), worker.BackupCollector(rt.Pool))
			return nil
		})
}

// openWebhooks reads the webhook settings; without WEBHOOK_SECRET_KEY nothing is delivered.
func openWebhooks(rt service.Runtime) (worker.Webhooks, error) {
	cfg, err := config.LoadWebhooks(rt.Getenv, rt.Config.Env)
	if err != nil || !cfg.Enabled {
		return worker.Webhooks{}, err
	}
	secrets, err := webhooks.NewSealer(cfg.SecretKey, cfg.PreviousKey)
	if err != nil {
		return worker.Webhooks{}, err
	}
	guard := webhooks.Guard{AllowLoopback: cfg.AllowLoopback}
	return worker.Webhooks{Secrets: secrets, Guard: guard, Client: webhooks.NewClient(webhooks.ClientConfig{Guard: guard, Proxy: cfg.Proxy})}, nil
}

// openStore reads STORE_CREDENTIAL_KEY; without it no store job runs. Store
// API calls go out through HTTPS_PROXY (ADR-0024).
func openStore(rt service.Runtime) (worker.Store, error) {
	cfg, err := config.LoadStore(rt.Getenv, rt.Config.Env)
	if err != nil || !cfg.Enabled {
		return worker.Store{}, err
	}
	keys, err := storerelease.NewSealer(cfg.CredentialKey, cfg.PreviousKey)
	return worker.Store{Keys: keys}, err
}

// openEmailAlerts reads SMTP_URL, MAIL_FROM, SMTP_PROXY and CUSTOMER_CONSOLE_URL;
// without SMTP_URL no alert email is sent.
func openEmailAlerts(rt service.Runtime) (worker.EmailAlerts, error) {
	mail, err := notify.LoadSMTP(rt.Getenv, rt.Config.Env.LocalOnly())
	if err != nil || mail == nil {
		return worker.EmailAlerts{}, err
	}
	console, err := config.ConsoleURL(rt.Getenv, rt.Config.Env)
	if err != nil {
		return worker.EmailAlerts{}, err
	}
	return worker.EmailAlerts{Mail: mail, ConsoleURL: console}, nil
}

// openContactMail reads SMTP_URL, MAIL_FROM, CONTACT_CONFIRM_URL and
// CONTACT_REPLY_TO; without a mail server or a confirm URL no contact email is sent.
func openContactMail(rt service.Runtime) (worker.ContactMail, error) {
	cfg, err := config.LoadContactMail(rt.Getenv, rt.Config.Env)
	if err != nil {
		return worker.ContactMail{}, err
	}
	mail, err := notify.LoadSMTP(rt.Getenv, rt.Config.Env.LocalOnly())
	if err != nil || mail == nil {
		return worker.ContactMail{}, err
	}
	return worker.ContactMail{Mail: mail, ConfirmURL: cfg.ConfirmURL, ReplyTo: cfg.ReplyTo}, nil
}
