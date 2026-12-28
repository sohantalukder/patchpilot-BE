package config

import (
	"errors"
	"strings"
)

// Store configures stored store credentials (ADR-0031). Enabled is false
// without STORE_CREDENTIAL_KEY: keys can't be saved, the worker runs no store
// jobs, and the CLI-only mode still works.
type Store struct {
	Enabled       bool
	CredentialKey string
	// PreviousKey still opens credentials during a rotation (docs/ops/key-rotation.md).
	PreviousKey string
}

// LoadStore reads STORE_CREDENTIAL_KEY: at least 32 characters, the same
// value in customer-api and the worker, and never a local development value
// outside local environments. The worker reaches the store APIs through
// HTTPS_PROXY, like every other fixed host (ADR-0024).
func LoadStore(getenv func(string) string, env Env) (Store, error) {
	key := getenv("STORE_CREDENTIAL_KEY")
	s := Store{CredentialKey: key, Enabled: key != "", PreviousKey: getenv("STORE_CREDENTIAL_KEY_PREVIOUS")}
	errs := []error{previousKeyErr("STORE_CREDENTIAL_KEY", key, s.PreviousKey, env)}
	if s.Enabled && len(key) < 32 {
		errs = append(errs, errors.New("STORE_CREDENTIAL_KEY must be at least 32 characters"))
	}
	if !env.LocalOnly() && strings.Contains(key, localPasswordMarker) {
		errs = append(errs, errors.New("STORE_CREDENTIAL_KEY is a local development value"))
	}
	return s, errors.Join(errs...)
}
