//go:build integration

package integration

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/worker"
)

// purgeScope lists every table holding organization rows, as purge_organization finds them.
const purgeScope = `SELECT format('%I.%I', c.table_schema, c.table_name) FROM information_schema.columns c
	JOIN information_schema.tables tb ON tb.table_schema = c.table_schema AND tb.table_name = c.table_name AND tb.table_type = 'BASE TABLE'
	WHERE c.column_name = 'org_id' AND c.table_schema IN ('public', 'ops') AND c.table_name <> 'organization_deletions' ORDER BY 1`

// asPurger runs fn as the owner role with the purge setting naming org, so it sees exactly what the purge sees.
func asPurger(t *testing.T, org string, fn func(tx pgx.Tx) error) {
	t.Helper()
	ctx := context.Background()
	err := pgx.BeginTxFunc(ctx, pool(t, ownerURL), pgx.TxOptions{}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('app.purge_org_id', $1, true), set_config('app.org_id', $1, true)", org); err != nil {
			return err
		}
		return fn(tx)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestDeleteOrganizationLocksRestoresAndPurges follows ADR-0038: only a recently
// signed-in owner naming the organization, with no live subscription, schedules
// the purge; the organization is then hidden and locked, an owner can restore
// it, and after the grace period the worker removes every row and keeps one record.
func TestDeleteOrganizationLocksRestoresAndPurges(t *testing.T) {
	ctx := context.Background()
	srv, dl := customerServer(t), deliveryServer(t)
	startWorker(t)
	owner, admin, developer := newCustomer(t, "owner"), newCustomer(t, "admin"), newCustomer(t, "developer")
	org := newOrgFor(t, orgClient(srv, owner), "Doomed Co").GetId()
	join(t, srv, owner, org, admin, customerv1.Role_ROLE_ADMIN)
	join(t, srv, owner, org, developer, customerv1.Role_ROLE_DEVELOPER)
	s := shipApp(t, srv, owner, org, newTrust(t), 1)
	recorded(t, dl, eventBatch(s, "install-del1", ev("session_start", s.update, time.Now().UTC().Add(-time.Minute), "")), 1)
	rollup(t)
	if _, err := ticketsClient(srv, developer).CreateTicket(ctx, req(&customerv1.CreateTicketRequest{OrganizationId: org, Subject: "Before we go", Body: "Thanks."})); err != nil {
		t.Fatal(err)
	}

	del := func(p person, name string) (*connect.Response[customerv1.DeleteOrganizationResponse], error) {
		return orgClient(srv, p).DeleteOrganization(ctx, req(&customerv1.DeleteOrganizationRequest{OrganizationId: org, ConfirmName: name}))
	}
	_, err := del(admin, "Doomed Co")
	wantCode(t, "admin deleting", err, connect.CodePermissionDenied)
	_, err = del(owner, "doomed co")
	wantCode(t, "a name that doesn't match", err, connect.CodeInvalidArgument)
	onPlan(t, uuid.MustParse(org), "pro")
	_, err = del(owner, "Doomed Co")
	wantCode(t, "a live subscription", err, connect.CodeFailedPrecondition)
	if err := execInTenant(pool(t, workerURL), uuid.MustParse(org), "UPDATE subscriptions SET status = 'canceled' WHERE org_id = $1", org); err != nil {
		t.Fatal(err)
	}
	res, err := del(owner, "Doomed Co")
	if err != nil {
		t.Fatal(err)
	}
	if at := res.Msg.GetData().GetDeleteTime().AsTime(); at.Before(time.Now().Add(29*24*time.Hour)) || at.After(time.Now().Add(31*24*time.Hour)) {
		t.Fatalf("delete time %v, want 30 days ahead", at)
	}

	// Locked: members get not found; only owners still list it, with the purge date.
	_, err = orgClient(srv, owner).GetOrganization(ctx, req(&customerv1.GetOrganizationRequest{OrganizationId: org}))
	wantCode(t, "owner reading a locked organization", err, connect.CodeNotFound)
	_, err = appClient(srv, developer).ListApps(ctx, req(&customerv1.ListAppsRequest{OrganizationId: org}))
	wantCode(t, "developer listing apps of a locked organization", err, connect.CodeNotFound)
	listed := func(p person) *customerv1.Organization {
		l, err := orgClient(srv, p).ListOrganizations(ctx, req(&customerv1.ListOrganizationsRequest{}))
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range l.Msg.GetData().GetOrganizations() {
			if o.GetId() == org {
				return o
			}
		}
		return nil
	}
	if o := listed(owner); o == nil || o.GetDeleteTime() == nil {
		t.Fatalf("owner's list = %v, want the organization with its delete time", o)
	}
	if o := listed(developer); o != nil {
		t.Fatal("a developer still lists the locked organization")
	}

	// Restore: owners only, then everything works again.
	restore := func(p person) error {
		_, err := orgClient(srv, p).RestoreOrganization(ctx, req(&customerv1.RestoreOrganizationRequest{OrganizationId: org}))
		return err
	}
	wantCode(t, "developer restoring", restore(developer), connect.CodeNotFound)
	if err := restore(owner); err != nil {
		t.Fatal(err)
	}
	if _, err := orgClient(srv, developer).GetOrganization(ctx, req(&customerv1.GetOrganizationRequest{OrganizationId: org})); err != nil {
		t.Fatalf("developer after restore: %v", err)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action IN ('organization.delete_requested', 'organization.restored') AND outcome = 'success'"); n != 2 {
		t.Fatalf("%d audit events for request and restore, want 2", n)
	}

	// Delete again, let the grace period pass, purge.
	if _, err := del(owner, "Doomed Co"); err != nil {
		t.Fatal(err)
	}
	if n, err := worker.PurgeOrganizations(ctx, pool(t, workerURL), testStore(t, "pp-worker"), testMonitorStore(t), slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil || n != 0 {
		t.Fatalf("purge before the grace period = %d %v, want 0", n, err)
	}
	// The request log is written in batches each second; let the last requests'
	// rows land before the organization becomes due, so the purge, not a
	// late batch, decides what remains.
	logged := func() (n int) {
		asPurger(t, org, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FROM ops.request_logs WHERE org_id = $1", org).Scan(&n)
		})
		return n
	}
	for prev := -1; prev != logged(); time.Sleep(1200 * time.Millisecond) {
		prev = logged()
	}
	asPurger(t, org, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE organizations SET delete_after = now() - interval '1 minute' WHERE id = $1", org)
		if err == nil {
			_, err = tx.Exec(ctx, "UPDATE organization_deletions SET delete_after = now() - interval '1 minute' WHERE org_id = $1", org)
		}
		return err
	})
	var tables []string
	asPurger(t, org, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, purgeScope)
		if err != nil {
			return err
		}
		tables, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if n, err := worker.PurgeOrganizations(ctx, pool(t, workerURL), testStore(t, "pp-worker"), testMonitorStore(t), slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil || n != 1 {
		t.Fatalf("purge = %d %v, want 1", n, err)
	}
	asPurger(t, org, func(tx pgx.Tx) error {
		for _, table := range tables {
			var n int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+table+" WHERE org_id = $1", org).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("%s keeps %d rows of the purged organization", table, n)
			}
		}
		var n int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM organizations WHERE id = $1", org).Scan(&n); err != nil || n != 0 {
			t.Errorf("organization row after purge: %d %v", n, err)
		}
		return nil
	})
	var name string
	var purged *time.Time
	if err := pool(t, workerURL).QueryRow(ctx, "SELECT name, purged_at FROM organization_deletions WHERE org_id = $1", org).Scan(&name, &purged); err != nil || name != "Doomed Co" || purged == nil {
		t.Fatalf("deletion record = %q %v %v, want the name and a purge time", name, purged, err)
	}
	_, err = orgClient(srv, owner).GetOrganization(ctx, req(&customerv1.GetOrganizationRequest{OrganizationId: org}))
	wantCode(t, "owner reading a purged organization", err, connect.CodeNotFound)
}

// TestEveryTenantTableIsPurgeable fails when a table with org_id has no purge
// policy, so purge_organization would leave its rows behind (ADR-0038).
// Partitions are left out: their rows are only reached through the parent's policies.
func TestEveryTenantTableIsPurgeable(t *testing.T) {
	ctx := context.Background()
	rows, err := pool(t, ownerURL).Query(ctx, `SELECT c.table_schema || '.' || c.table_name FROM information_schema.columns c
		JOIN information_schema.tables tb ON tb.table_schema = c.table_schema AND tb.table_name = c.table_name AND tb.table_type = 'BASE TABLE'
		WHERE c.column_name = 'org_id' AND c.table_schema IN ('public', 'ops') AND c.table_name <> 'organization_deletions'
		  AND NOT (SELECT relispartition FROM pg_class WHERE oid = format('%I.%I', c.table_schema, c.table_name)::regclass)
		  AND NOT EXISTS (SELECT 1 FROM pg_policies p WHERE p.schemaname = c.table_schema AND p.tablename = c.table_name AND p.policyname = c.table_name || '_purge')`)
	if err != nil {
		t.Fatal(err)
	}
	missing, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) > 0 {
		t.Fatalf("tables without a purge policy (add <table>_purge FOR ALL TO pp_owner as in migration 00043): %v", missing)
	}
}
