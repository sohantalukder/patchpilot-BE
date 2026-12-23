//go:build integration

// Package integration runs against a real PostgreSQL started by `make integration`,
// connecting as the same runtime roles the binaries use.
package integration

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sohantalukder/patchpilot/internal/platform/db"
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

const (
	insufficientPrivilege = "42501" // also raised for RLS WITH CHECK violations
	invalidTextRep        = "22P02"
)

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

func TestRuntimeRolesAreUnprivileged(t *testing.T) {
	owner := pool(t, "PP_TEST_OWNER_URL")
	ctx := context.Background()

	rows, _ := owner.Query(ctx, `SELECT rolname FROM pg_roles
		WHERE rolname IN ('pp_customer_api','pp_admin_api','pp_delivery_api','pp_worker')
		  AND NOT rolsuper AND NOT rolbypassrls AND NOT rolcreaterole AND NOT rolcreatedb`)
	safe, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(safe) != 4 {
		t.Fatalf("expected 4 unprivileged runtime roles, got %v (err %v)", safe, err)
	}

	rows, _ = owner.Query(ctx, `SELECT tablename FROM pg_tables WHERE schemaname = 'public' AND tableowner <> 'pp_owner'`)
	foreign, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(foreign) != 0 {
		t.Fatalf("tables not owned by pp_owner: %v (err %v)", foreign, err)
	}
}

func TestEveryPublicTableForcesRLS(t *testing.T) {
	owner := pool(t, "PP_TEST_OWNER_URL")
	rows, _ := owner.Query(context.Background(), `SELECT c.relname, c.relrowsecurity AND c.relforcerowsecurity
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p') AND c.relname <> 'goose_db_version'`)
	type tbl struct {
		Name   string
		Forced bool
	}
	tables, err := pgx.CollectRows(rows, pgx.RowToStructByPos[tbl])
	if err != nil {
		t.Fatal(err)
	}
	if len(tables) == 0 {
		t.Fatal("no tables found; migrations did not run")
	}
	for _, tb := range tables {
		if !tb.Forced {
			t.Errorf("table %s does not have forced row-level security", tb.Name)
		}
	}
}

func TestTenantIsolation(t *testing.T) {
	cust := pool(t, "PP_TEST_CUSTOMER_URL")
	ctx := context.Background()
	orgA, orgB := newOrg(t, cust, "tenant a"), newOrg(t, cust, "tenant b")

	t.Run("sees only own organization", func(t *testing.T) {
		err := db.InTenantTx(ctx, cust, orgA, func(tx pgx.Tx) error {
			rows, _ := tx.Query(ctx, "SELECT id FROM organizations")
			ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
			if err != nil {
				return err
			}
			if !slices.Equal(ids, []uuid.UUID{orgA}) {
				t.Errorf("tenant A sees %v, want only %v", ids, orgA)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("cannot update another tenant by id", func(t *testing.T) {
		err := db.InTenantTx(ctx, cust, orgA, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, "UPDATE organizations SET name = 'pwned' WHERE id = $1", orgB)
			if err == nil && tag.RowsAffected() != 0 {
				t.Errorf("updated %d rows of tenant B", tag.RowsAffected())
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	})

	t.Run("cannot write rows for another tenant", func(t *testing.T) {
		err := db.InTenantTx(ctx, cust, orgA, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "INSERT INTO audit_events (org_id, action, outcome, request_id) VALUES ($1, 'x', 'success', 'r1')", orgB)
			return err
		})
		if sqlState(err) != insufficientPrivilege {
			t.Fatalf("cross-tenant insert err = %v, want RLS violation", err)
		}

		err = db.InTenantTx(ctx, cust, orgA, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "INSERT INTO organizations (id, name) VALUES ($1, 'other')", uuid.Must(uuid.NewV7()))
			return err
		})
		if sqlState(err) != insufficientPrivilege {
			t.Fatalf("creating an org outside context err = %v, want RLS violation", err)
		}
	})

	t.Run("child rows are isolated", func(t *testing.T) {
		err := db.InTenantTx(ctx, cust, orgA, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "INSERT INTO audit_events (org_id, action, outcome, request_id) VALUES ($1, 'org.created', 'success', 'r2')", orgA)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		var n int
		err = db.InTenantTx(ctx, cust, orgB, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FROM audit_events WHERE org_id = $1", orgA).Scan(&n)
		})
		if err != nil || n != 0 {
			t.Fatalf("tenant B sees %d of tenant A's audit events (err %v)", n, err)
		}
	})
}

func TestNoTenantContextSeesNothing(t *testing.T) {
	cust := pool(t, "PP_TEST_CUSTOMER_URL")
	ctx := context.Background()
	newOrg(t, cust, "exists")

	var n int
	if err := cust.QueryRow(ctx, "SELECT count(*) FROM organizations").Scan(&n); err != nil || n != 0 {
		t.Fatalf("without context saw %d organizations (err %v)", n, err)
	}
	_, err := cust.Exec(ctx, "INSERT INTO organizations (name) VALUES ('no context')")
	if sqlState(err) != insufficientPrivilege {
		t.Fatalf("insert without context err = %v, want RLS violation", err)
	}
}

func TestTenantContextDoesNotLeakAcrossPooledConnections(t *testing.T) {
	cfg, err := pgxpool.ParseConfig(os.Getenv("PP_TEST_CUSTOMER_URL"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	single, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer single.Close()
	ctx := context.Background()
	org := newOrg(t, single, "leak check")

	check := func(when string) {
		t.Helper()
		var setting string
		var n int
		if err := single.QueryRow(ctx, "SELECT coalesce(current_setting('app.org_id', true), ''), (SELECT count(*) FROM organizations)").Scan(&setting, &n); err != nil {
			t.Fatal(err)
		}
		if setting != "" || n != 0 {
			t.Fatalf("%s: connection kept tenant context %q and sees %d orgs", when, setting, n)
		}
	}
	check("after commit")

	_ = db.InTenantTx(ctx, single, org, func(pgx.Tx) error { return errors.New("force rollback") })
	check("after rollback")
}

func TestInTenantTxRejectsNilOrg(t *testing.T) {
	cust := pool(t, "PP_TEST_CUSTOMER_URL")
	if err := db.InTenantTx(context.Background(), cust, uuid.Nil, func(pgx.Tx) error { return nil }); err == nil {
		t.Fatal("nil organization id accepted")
	}
}

func TestMalformedTenantContextFailsClosed(t *testing.T) {
	cust := pool(t, "PP_TEST_CUSTOMER_URL")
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

func TestCustomerRoleCannotRewriteHistoryOrIDs(t *testing.T) {
	cust := pool(t, "PP_TEST_CUSTOMER_URL")
	ctx := context.Background()
	org := newOrg(t, cust, "append only")
	for _, stmt := range []string{
		"UPDATE audit_events SET outcome = 'success'",
		"DELETE FROM audit_events",
		"DELETE FROM organizations",
		"UPDATE organizations SET id = uuidv7()",
		"TRUNCATE audit_events",
	} {
		err := db.InTenantTx(ctx, cust, org, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, stmt)
			return err
		})
		if sqlState(err) != insufficientPrivilege {
			t.Errorf("%q err = %v, want permission denied", stmt, err)
		}
	}
}

func TestOtherRolesHaveNoTenantTableAccess(t *testing.T) {
	ctx := context.Background()
	for _, env := range []string{"PP_TEST_ADMIN_URL", "PP_TEST_DELIVERY_URL", "PP_TEST_WORKER_URL"} {
		p := pool(t, env)
		for _, table := range []string{"organizations", "audit_events", "goose_db_version"} {
			_, err := p.Exec(ctx, "SELECT 1 FROM "+table+" LIMIT 1")
			if sqlState(err) != insufficientPrivilege {
				t.Errorf("%s reading %s: err = %v, want permission denied", env, table, err)
			}
		}
	}
}
