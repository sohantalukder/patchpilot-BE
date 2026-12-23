//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestRuntimeRolesAreUnprivileged(t *testing.T) {
	owner := pool(t, ownerURL)
	rows, _ := owner.Query(context.Background(), `SELECT rolname FROM pg_roles
		WHERE rolname IN ('pp_customer_api','pp_admin_api','pp_delivery_api','pp_worker')
		  AND NOT rolsuper AND NOT rolbypassrls AND NOT rolcreaterole AND NOT rolcreatedb`)
	safe, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(safe) != 4 {
		t.Fatalf("expected 4 unprivileged runtime roles, got %v (err %v)", safe, err)
	}
}

func TestTablesAreOwnedByMigrationRole(t *testing.T) {
	owner := pool(t, ownerURL)
	rows, _ := owner.Query(context.Background(), `SELECT tablename FROM pg_tables WHERE schemaname = 'public' AND tableowner <> 'pp_owner'`)
	foreign, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(foreign) != 0 {
		t.Fatalf("tables not owned by pp_owner: %v (err %v)", foreign, err)
	}
}
