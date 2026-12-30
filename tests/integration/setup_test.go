//go:build integration

// Package integration runs against a real PostgreSQL started by `make integration`,
// connecting as the same runtime roles the binaries use.
package integration

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sohantalukder/patchpilot/internal/platform/db"
)

// Database URLs, one per role, set by `make integration`.
const (
	ownerURL    = "PP_TEST_OWNER_URL"
	customerURL = "PP_TEST_CUSTOMER_URL"
	adminURL    = "PP_TEST_ADMIN_URL"
	deliveryURL = "PP_TEST_DELIVERY_URL"
	workerURL   = "PP_TEST_WORKER_URL"
	ingestURL   = "PP_TEST_INGEST_URL"
)

// PostgreSQL error codes the tests expect.
const (
	insufficientPrivilege = "42501" // also raised for RLS WITH CHECK violations
	invalidTextRep        = "22P02"
)

func pool(t *testing.T, envVar string) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv(envVar)
	if url == "" {
		t.Fatalf("%s not set; run `make integration`", envVar)
	}
	p, err := db.Connect(context.Background(), url, "integration-test")
	if err != nil {
		t.Fatalf("connect %s: %v", envVar, err)
	}
	t.Cleanup(p.Close)
	return p
}

func sqlState(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

func newOrg(t *testing.T, p *pgxpool.Pool, name string) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	err := db.InTenantTx(context.Background(), p, id, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), "INSERT INTO organizations (id, name) VALUES ($1, $2)", id, name)
		return err
	})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	return id
}

func execInTenant(p *pgxpool.Pool, org uuid.UUID, sql string, args ...any) error {
	ctx := context.Background()
	return db.InTenantTx(ctx, p, org, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, sql, args...)
		return err
	})
}
