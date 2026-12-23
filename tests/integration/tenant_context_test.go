//go:build integration

package integration

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sohantalukder/patchpilot/internal/platform/db"
)

func TestTenantContextDoesNotLeakAcrossPooledConnections(t *testing.T) {
	cfg, err := pgxpool.ParseConfig(os.Getenv(customerURL))
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1 // every query below reuses the same connection
	single, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer single.Close()
	ctx := context.Background()
	org := newOrg(t, single, "leak check")

	assertClean := func(when string) {
		t.Helper()
		var setting string
		var n int
		err := single.QueryRow(ctx, "SELECT coalesce(current_setting('app.org_id', true), ''), (SELECT count(*) FROM organizations)").Scan(&setting, &n)
		if err != nil {
			t.Fatal(err)
		}
		if setting != "" || n != 0 {
			t.Fatalf("%s: connection kept tenant context %q and sees %d orgs", when, setting, n)
		}
	}
	assertClean("after commit")

	_ = db.InTenantTx(ctx, single, org, func(pgx.Tx) error { return errors.New("force rollback") })
	assertClean("after rollback")
}

func TestInTenantTxRejectsNilOrg(t *testing.T) {
	cust := pool(t, customerURL)
	if err := db.InTenantTx(context.Background(), cust, uuid.Nil, func(pgx.Tx) error { return nil }); err == nil {
		t.Fatal("nil organization id accepted")
	}
}

func TestMalformedTenantContextFailsClosed(t *testing.T) {
	cust := pool(t, customerURL)
	ctx := context.Background()
	err := pgx.BeginTxFunc(ctx, cust, pgx.TxOptions{}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('app.org_id', 'not-a-uuid', true)"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "SELECT * FROM organizations")
		return err
	})
	if sqlState(err) != invalidTextRep {
		t.Fatalf("malformed context err = %v, want invalid uuid error", err)
	}
}
