//go:build integration

package integration

import (
	"context"
	"testing"
)

func TestCustomerRoleCannotRewriteHistoryOrIDs(t *testing.T) {
	cust := pool(t, customerURL)
	org := newOrg(t, cust, "append only")
	for _, stmt := range []string{
		"UPDATE audit_events SET outcome = 'success'",
		"DELETE FROM audit_events",
		"TRUNCATE audit_events",
		"DELETE FROM organizations",
		"UPDATE organizations SET id = uuidv7()",
	} {
		if err := execInTenant(cust, org, stmt); sqlState(err) != insufficientPrivilege {
			t.Errorf("%q err = %v, want permission denied", stmt, err)
		}
	}
}

func TestOtherRolesHaveNoTenantTableAccess(t *testing.T) {
	ctx := context.Background()
	for _, env := range []string{adminURL, deliveryURL, workerURL} {
		p := pool(t, env)
		for _, table := range []string{"organizations", "audit_events"} {
			if _, err := p.Exec(ctx, "SELECT 1 FROM "+table+" LIMIT 1"); sqlState(err) != insufficientPrivilege {
				t.Errorf("%s reading %s: err = %v, want permission denied", env, table, err)
			}
		}
	}
}

func TestRuntimeRolesCannotReadMigrationState(t *testing.T) {
	ctx := context.Background()
	for _, env := range []string{customerURL, adminURL, deliveryURL, workerURL} {
		if _, err := pool(t, env).Exec(ctx, "SELECT 1 FROM goose_db_version LIMIT 1"); sqlState(err) != insufficientPrivilege {
			t.Errorf("%s reading goose_db_version: err = %v, want permission denied", env, err)
		}
	}
}

func TestOnlyTheCustomerRoleReachesTheAuthSchema(t *testing.T) {
	ctx := context.Background()
	for _, env := range []string{adminURL, deliveryURL, workerURL} {
		for _, table := range []string{"auth.identities", "auth.sessions", "auth.login_flows"} {
			if _, err := pool(t, env).Exec(ctx, "SELECT 1 FROM "+table+" LIMIT 1"); sqlState(err) != insufficientPrivilege {
				t.Errorf("%s reading %s: err = %v, want permission denied", env, table, err)
			}
		}
	}
	cust := pool(t, customerURL)
	for _, stmt := range []string{
		"DELETE FROM auth.sessions",
		"UPDATE auth.sessions SET token_hash = token_hash",
		"UPDATE auth.identities SET subject = subject",
		"DELETE FROM auth.identities",
	} {
		if _, err := cust.Exec(ctx, stmt); sqlState(err) != insufficientPrivilege {
			t.Errorf("customer role %q: err = %v, want permission denied", stmt, err)
		}
	}
}

func TestOnlyTheAdminRoleReachesTheStaffSchema(t *testing.T) {
	ctx := context.Background()
	for _, env := range []string{customerURL, deliveryURL, workerURL} {
		for _, table := range []string{"staff.identities", "staff.sessions", "staff.login_flows"} {
			if _, err := pool(t, env).Exec(ctx, "SELECT 1 FROM "+table+" LIMIT 1"); sqlState(err) != insufficientPrivilege {
				t.Errorf("%s reading %s: err = %v, want permission denied", env, table, err)
			}
		}
	}
	adm := pool(t, adminURL)
	for _, stmt := range []string{
		"DELETE FROM staff.sessions",
		"UPDATE staff.sessions SET token_hash = token_hash",
		"UPDATE staff.identities SET subject = subject",
		"DELETE FROM staff.identities",
	} {
		if _, err := adm.Exec(ctx, stmt); sqlState(err) != insufficientPrivilege {
			t.Errorf("admin role %q: err = %v, want permission denied", stmt, err)
		}
	}
}

func TestTenancyTablesAreCustomerOnlyAndAuditIsAppendOnly(t *testing.T) {
	ctx := context.Background()
	for _, env := range []string{deliveryURL, workerURL} {
		for _, table := range []string{"memberships", "invitations", "apps", "app_platforms", "runtimes", "releases"} {
			if env == deliveryURL && table == "runtimes" {
				continue // checked column by column below
			}
			if _, err := pool(t, env).Exec(ctx, "SELECT 1 FROM "+table+" LIMIT 1"); sqlState(err) != insufficientPrivilege {
				t.Errorf("%s reading %s: err = %v, want permission denied", env, table, err)
			}
		}
	}
	// Runtimes: delivery reads only what event validation needs (ADR-0017 §2).
	if _, err := pool(t, deliveryURL).Exec(ctx, "SELECT fingerprint, inputs FROM runtimes LIMIT 1"); sqlState(err) != insufficientPrivilege {
		t.Errorf("delivery reading runtime columns beyond id, org, app and platform: err = %v, want permission denied", err)
	}
	if _, err := pool(t, deliveryURL).Exec(ctx, "SELECT id, org_id, app_id, platform FROM runtimes LIMIT 1"); err != nil {
		t.Errorf("delivery reading runtime IDs: %v", err)
	}
	// Channels: the worker can't read them; delivery reads only the columns a check needs (ADR-0015).
	if _, err := pool(t, workerURL).Exec(ctx, "SELECT 1 FROM channels LIMIT 1"); sqlState(err) != insufficientPrivilege {
		t.Errorf("worker reading channels: err = %v, want permission denied", err)
	}
	if _, err := pool(t, deliveryURL).Exec(ctx, "SELECT protected, created_at FROM channels LIMIT 1"); sqlState(err) != insufficientPrivilege {
		t.Errorf("delivery reading channel columns beyond id, org, app and name: err = %v, want permission denied", err)
	}
	if _, err := pool(t, deliveryURL).Exec(ctx, "SELECT id, org_id, app_id, name FROM channels LIMIT 1"); err != nil {
		t.Errorf("delivery reading channel names: %v", err)
	}
	for _, stmt := range []string{
		"SELECT 1 FROM staff.role_assignments", "SELECT 1 FROM staff.audit_events",
		"UPDATE invitations SET token_hash = token_hash", "UPDATE invitations SET email = email",
		"UPDATE memberships SET identity_id = identity_id", "UPDATE memberships SET org_id = org_id",
	} {
		if _, err := pool(t, customerURL).Exec(ctx, stmt); sqlState(err) != insufficientPrivilege {
			t.Errorf("customer role %q: err = %v, want permission denied", stmt, err)
		}
	}
	for _, stmt := range []string{"UPDATE staff.audit_events SET outcome = 'success'", "DELETE FROM staff.audit_events", "UPDATE staff.role_assignments SET role = role"} {
		if _, err := pool(t, adminURL).Exec(ctx, stmt); sqlState(err) != insufficientPrivilege {
			t.Errorf("admin role %q: err = %v, want permission denied", stmt, err)
		}
	}
}
