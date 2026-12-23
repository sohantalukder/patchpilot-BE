//go:build integration

package integration

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sohantalukder/patchpilot/internal/platform/db"
)

func TestEveryPublicTableForcesRLS(t *testing.T) {
	owner := pool(t, ownerURL)
	rows, _ := owner.Query(context.Background(), `SELECT c.relname, c.relrowsecurity AND c.relforcerowsecurity
		FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p') AND c.relname <> 'goose_db_version'`)
	type table struct {
		Name   string
		Forced bool
	}
	tables, err := pgx.CollectRows(rows, pgx.RowToStructByPos[table])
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

func TestTenantSeesOnlyOwnOrganization(t *testing.T) {
	cust := pool(t, customerURL)
	ctx := context.Background()
	orgA, _ := newOrg(t, cust, "tenant a"), newOrg(t, cust, "tenant b")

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
}

func TestTenantCannotUpdateAnotherTenantByID(t *testing.T) {
	cust := pool(t, customerURL)
	ctx := context.Background()
	orgA, orgB := newOrg(t, cust, "tenant a"), newOrg(t, cust, "tenant b")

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
}

func TestTenantCannotWriteRowsForAnotherTenant(t *testing.T) {
	cust := pool(t, customerURL)
	orgA, orgB := newOrg(t, cust, "tenant a"), newOrg(t, cust, "tenant b")

	err := execInTenant(cust, orgA, "INSERT INTO audit_events (org_id, action, outcome, request_id) VALUES ($1, 'x', 'success', 'r1')", orgB)
	if sqlState(err) != insufficientPrivilege {
		t.Fatalf("cross-tenant insert err = %v, want RLS violation", err)
	}

	err = execInTenant(cust, orgA, "INSERT INTO organizations (id, name) VALUES ($1, 'other')", uuid.Must(uuid.NewV7()))
	if sqlState(err) != insufficientPrivilege {
		t.Fatalf("creating an org outside context err = %v, want RLS violation", err)
	}
}

func TestChildRowsAreIsolated(t *testing.T) {
	cust := pool(t, customerURL)
	ctx := context.Background()
	orgA, orgB := newOrg(t, cust, "tenant a"), newOrg(t, cust, "tenant b")

	if err := execInTenant(cust, orgA, "INSERT INTO audit_events (org_id, action, outcome, request_id) VALUES ($1, 'org.created', 'success', 'r2')", orgA); err != nil {
		t.Fatal(err)
	}
	var n int
	err := db.InTenantTx(ctx, cust, orgB, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT count(*) FROM audit_events WHERE org_id = $1", orgA).Scan(&n)
	})
	if err != nil || n != 0 {
		t.Fatalf("tenant B sees %d of tenant A's audit events (err %v)", n, err)
	}
}

func TestNoTenantContextSeesNothing(t *testing.T) {
	cust := pool(t, customerURL)
	ctx := context.Background()
	newOrg(t, cust, "exists")

	var n int
	if err := cust.QueryRow(ctx, "SELECT count(*) FROM organizations").Scan(&n); err != nil || n != 0 {
		t.Fatalf("without context saw %d organizations (err %v)", n, err)
	}
	if _, err := cust.Exec(ctx, "INSERT INTO organizations (name) VALUES ('no context')"); sqlState(err) != insufficientPrivilege {
		t.Fatalf("insert without context err = %v, want RLS violation", err)
	}
}
