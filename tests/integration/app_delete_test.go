//go:build integration

package integration

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sohantalukder/patchpilot/internal/domain/artifacts"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/worker"
)

// appPurgeScope lists every table purge_app empties, as it finds them.
const appPurgeScope = `SELECT format('%I.%I', c.table_schema, c.table_name) FROM information_schema.columns c
	JOIN information_schema.tables tb ON tb.table_schema = c.table_schema AND tb.table_name = c.table_name AND tb.table_type = 'BASE TABLE'
	WHERE c.column_name = 'app_id' AND c.table_schema IN ('public', 'ops') AND c.table_name <> 'usage_ledger' ORDER BY 1`

// TestUpdateApp follows ADR-0040: owners and admins rename an app, change a
// store ID and add a platform; developers can't; bad input is refused.
func TestUpdateApp(t *testing.T) {
	ctx := context.Background()
	srv := customerServer(t)
	owner, admin, developer := newCustomer(t, "owner"), newCustomer(t, "admin"), newCustomer(t, "developer")
	org := newOrgFor(t, orgClient(srv, owner), "Edit Co").GetId()
	join(t, srv, owner, org, admin, customerv1.Role_ROLE_ADMIN)
	join(t, srv, owner, org, developer, customerv1.Role_ROLE_DEVELOPER)
	app := newApp(t, srv, owner, org, slugFor("edit"))

	update := func(p person, name string, platforms ...*customerv1.AppPlatform) (*customerv1.App, error) {
		res, err := appClient(srv, p).UpdateApp(ctx, req(&customerv1.UpdateAppRequest{OrganizationId: org, AppId: app.GetId(), Name: name, Platforms: platforms}))
		if err != nil {
			return nil, err
		}
		return res.Msg.GetData().GetApp(), nil
	}
	android := func(id string) *customerv1.AppPlatform {
		return &customerv1.AppPlatform{Platform: customerv1.Platform_PLATFORM_ANDROID, StoreId: id}
	}
	_, err := update(developer, "Nope")
	wantCode(t, "developer editing", err, connect.CodePermissionDenied)
	_, err = update(admin, "")
	wantCode(t, "empty name", err, connect.CodeInvalidArgument)
	_, err = update(admin, "Fine", android("not a store id"))
	wantCode(t, "bad store ID", err, connect.CodeInvalidArgument)
	_, err = update(admin, "Fine", android("com.example.a"), android("com.example.b"))
	wantCode(t, "a platform twice", err, connect.CodeInvalidArgument)

	got, err := update(admin, "Renamed", android("com.example.renamed"),
		&customerv1.AppPlatform{Platform: customerv1.Platform_PLATFORM_IOS, StoreId: "com.example.renamed.ios"})
	if err != nil {
		t.Fatal(err)
	}
	if got.GetName() != "Renamed" || got.GetSlug() != app.GetSlug() || len(got.GetPlatforms()) != 2 {
		t.Fatalf("updated app = %v, want the new name, the same slug and two platforms", got)
	}
	for _, p := range got.GetPlatforms() {
		if p.GetPlatform() == customerv1.Platform_PLATFORM_ANDROID && p.GetStoreId() != "com.example.renamed" {
			t.Fatalf("android store ID = %q", p.GetStoreId())
		}
	}
	// Platforms not listed stay.
	if got, err = update(owner, "Renamed again"); err != nil || len(got.GetPlatforms()) != 2 {
		t.Fatalf("rename only = %v %v, want both platforms kept", got, err)
	}
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action = 'app.update' AND outcome = 'success'"); n != 2 {
		t.Fatalf("%d app.update audit events, want 2", n)
	}
	_, err = appClient(srv, owner).UpdateApp(ctx, req(&customerv1.UpdateAppRequest{OrganizationId: org, AppId: uuid.NewString(), Name: "Ghost"}))
	wantCode(t, "unknown app", err, connect.CodeNotFound)
	other := newOrgFor(t, orgClient(srv, owner), "Other Edit Co").GetId()
	_, err = appClient(srv, owner).UpdateApp(ctx, req(&customerv1.UpdateAppRequest{OrganizationId: other, AppId: app.GetId(), Name: "Cross"}))
	wantCode(t, "app through another organization", err, connect.CodeNotFound)
}

// TestDeleteAppLocksRestoresAndPurges follows ADR-0040: only an owner naming
// the app schedules the purge; the app and its rows are then invisible to
// members and API tokens (owners still list it), delivery keeps accepting
// devices, an owner can restore, and after the grace period the worker removes
// every row and the files no other app uses.
func TestDeleteAppLocksRestoresAndPurges(t *testing.T) {
	ctx := context.Background()
	srv, dl := customerServer(t), deliveryServer(t)
	startWorker(t)
	owner, admin, developer := newCustomer(t, "owner"), newCustomer(t, "admin"), newCustomer(t, "developer")
	org := newOrgFor(t, orgClient(srv, owner), "App Delete Co").GetId()
	join(t, srv, owner, org, admin, customerv1.Role_ROLE_ADMIN)
	join(t, srv, owner, org, developer, customerv1.Role_ROLE_DEVELOPER)
	keys := newTrust(t)
	s := shipApp(t, srv, owner, org, keys, 1)
	keep := shipApp(t, srv, owner, org, keys, 1) // same bundle bytes: its verified objects must survive
	recorded(t, dl, eventBatch(s, "install-appdel", ev("session_start", s.update, time.Now().UTC().Add(-time.Minute), "")), 1)
	rollup(t)
	name := func() string {
		a, err := appClient(srv, owner).GetApp(ctx, req(&customerv1.GetAppRequest{OrganizationId: org, AppId: s.app}))
		if err != nil {
			t.Fatal(err)
		}
		return a.Msg.GetData().GetApp().GetName()
	}()

	del := func(p person, confirm string) (*connect.Response[customerv1.DeleteAppResponse], error) {
		return appClient(srv, p).DeleteApp(ctx, req(&customerv1.DeleteAppRequest{OrganizationId: org, AppId: s.app, ConfirmName: confirm}))
	}
	_, err := del(admin, name)
	wantCode(t, "admin deleting", err, connect.CodePermissionDenied)
	_, err = del(owner, name+"x")
	wantCode(t, "a name that doesn't match", err, connect.CodeInvalidArgument)
	res, err := del(owner, name)
	if err != nil {
		t.Fatal(err)
	}
	if at := res.Msg.GetData().GetDeleteTime().AsTime(); at.Before(time.Now().Add(29*24*time.Hour)) || at.After(time.Now().Add(31*24*time.Hour)) {
		t.Fatalf("delete time %v, want 30 days ahead", at)
	}
	_, err = del(owner, name)
	wantCode(t, "deleting twice", err, connect.CodeNotFound)

	// Locked: reads, writes and tokens get not found or nothing; owners list it with the date.
	_, err = appClient(srv, owner).GetApp(ctx, req(&customerv1.GetAppRequest{OrganizationId: org, AppId: s.app}))
	wantCode(t, "owner reading a deleted app", err, connect.CodeNotFound)
	_, err = appClient(srv, admin).UpdateApp(ctx, req(&customerv1.UpdateAppRequest{OrganizationId: org, AppId: s.app, Name: "Zombie"}))
	wantCode(t, "admin editing a deleted app", err, connect.CodeNotFound)
	if ups, err := appClient(srv, owner).ListUpdates(ctx, req(&customerv1.ListUpdatesRequest{OrganizationId: org, AppId: s.app})); err == nil && len(ups.Msg.GetData().GetUpdates()) > 0 {
		t.Fatal("updates of a deleted app are still listed")
	}
	if code, _ := rest(t, srv, "GET", "/v1/apps/"+s.app, s.token, nil); code != 404 {
		t.Fatalf("API token reading a deleted app: status %d, want 404", code)
	}
	listed := func(p person) *customerv1.App {
		l, err := appClient(srv, p).ListApps(ctx, req(&customerv1.ListAppsRequest{OrganizationId: org}))
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range l.Msg.GetData().GetApps() {
			if a.GetId() == s.app {
				return a
			}
		}
		return nil
	}
	if a := listed(owner); a == nil || a.GetDeleteTime() == nil || len(a.GetPlatforms()) == 0 {
		t.Fatalf("owner's list = %v, want the app with its delete time and platforms", a)
	}
	if listed(developer) != nil {
		t.Fatal("a developer still lists the deleted app")
	}
	recorded(t, dl, eventBatch(s, "install-appdel", ev("session_start", s.update, time.Now().UTC(), "")), 1)

	restore := func(p person) error {
		_, err := appClient(srv, p).RestoreApp(ctx, req(&customerv1.RestoreAppRequest{OrganizationId: org, AppId: s.app}))
		return err
	}
	wantCode(t, "admin restoring", restore(admin), connect.CodePermissionDenied)
	if err := restore(owner); err != nil {
		t.Fatal(err)
	}
	if _, err := appClient(srv, developer).GetApp(ctx, req(&customerv1.GetAppRequest{OrganizationId: org, AppId: s.app})); err != nil {
		t.Fatalf("developer after restore: %v", err)
	}
	wantCode(t, "restoring a live app", restore(owner), connect.CodeNotFound)
	if n := countInOrg(t, org, "SELECT count(*) FROM audit_events WHERE action IN ('app.delete_requested', 'app.restored') AND outcome = 'success'"); n != 2 {
		t.Fatalf("%d audit events for request and restore, want 2", n)
	}

	// Delete again, let the grace period pass, purge.
	if _, err := del(owner, name); err != nil {
		t.Fatal(err)
	}
	purge := func() (int, error) {
		return worker.PurgeApps(ctx, pool(t, workerURL), testStore(t, "pp-worker"), testMonitorStore(t), slog.New(slog.NewTextHandler(io.Discard, nil)))
	}
	if n, err := purge(); err != nil || n != 0 {
		t.Fatalf("purge before the grace period = %d %v, want 0", n, err)
	}
	var shared []string
	asPurger(t, org, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "UPDATE apps SET delete_after = now() - interval '1 minute' WHERE id = $1", s.app); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO usage_ledger (org_id, app_id, installation_id, update_id, month) VALUES ($1, $2, 'install-appdel', $3, date_trunc('month', now())::date)", org, s.app, s.update); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "SELECT sha256 FROM artifacts WHERE app_id = $1 INTERSECT SELECT sha256 FROM artifacts WHERE app_id = $2", s.app, keep.app)
		if err != nil {
			return err
		}
		shared, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if len(shared) == 0 {
		t.Fatal("the two apps share no bundle bytes; the shared-object check needs them")
	}
	if n, err := purge(); err != nil || n != 1 {
		t.Fatalf("purge = %d %v, want 1", n, err)
	}
	asPurger(t, org, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, appPurgeScope)
		if err != nil {
			return err
		}
		tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, table := range tables {
			var n int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+table+" WHERE app_id = $1", s.app).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("%s keeps %d rows of the purged app", table, n)
			}
		}
		var n int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM apps WHERE id = $1", s.app).Scan(&n); err != nil || n != 0 {
			t.Errorf("app row after purge: %d %v", n, err)
		}
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM usage_ledger WHERE app_id = $1", s.app).Scan(&n); err != nil || n == 0 {
			t.Errorf("usage ledger after purge: %d rows %v, want the billing record kept", n, err)
		}
		return nil
	})
	for _, sum := range shared {
		created, err := testStore(t, "pp-worker").PutVerified(ctx, artifacts.VerifiedKey(uuid.MustParse(org), sum), bytes.NewReader(nil), 0)
		if err != nil || created {
			t.Fatalf("verified object %s still used by another app: created again = %v %v, want kept", sum, created, err)
		}
	}
	if _, err := appClient(srv, developer).GetApp(ctx, req(&customerv1.GetAppRequest{OrganizationId: org, AppId: keep.app})); err != nil {
		t.Fatalf("the other app after the purge: %v", err)
	}
}

// TestEveryAppTableFollowsItsApp fails when a table with app_id lacks the
// <table>_app_live policy, so a deleted app's rows would stay visible (ADR-0040).
// Partitions are left out: their rows are only reached through the parent's policies.
func TestEveryAppTableFollowsItsApp(t *testing.T) {
	rows, err := pool(t, ownerURL).Query(context.Background(), `SELECT c.table_schema || '.' || c.table_name FROM information_schema.columns c
		JOIN information_schema.tables tb ON tb.table_schema = c.table_schema AND tb.table_name = c.table_name AND tb.table_type = 'BASE TABLE'
		WHERE c.column_name = 'app_id' AND c.table_schema IN ('public', 'ops') AND c.table_name <> 'usage_ledger'
		  AND NOT (SELECT relispartition FROM pg_class WHERE oid = format('%I.%I', c.table_schema, c.table_name)::regclass)
		  AND NOT EXISTS (SELECT 1 FROM pg_policies p WHERE p.schemaname = c.table_schema AND p.tablename = c.table_name AND p.policyname = c.table_name || '_app_live')`)
	if err != nil {
		t.Fatal(err)
	}
	missing, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) > 0 {
		t.Fatalf("tables without an app lock policy (add <table>_app_live AS RESTRICTIVE TO pp_customer_api as in migration 00045): %v", missing)
	}
}
