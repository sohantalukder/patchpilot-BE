package main

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// dayTables are the tables partitioned by day (ADR-0036 §15): back is how
// many past days must have a partition, keep how many past days are kept.
var dayTables = []struct {
	parent     string
	back, keep int
}{
	{"monitor_record_ids", 0, 3},
	{"app_sessions", 8, 8},
	{"app_log_records_r7", 0, 7},
	{"app_log_records_r30", 0, 30},
	{"app_log_records_r90", 0, 90},
	{"app_error_events_r7", 0, 7},
	{"app_error_events_r30", 0, 30},
	{"app_error_events_r90", 0, 90},
	{"app_spans_r7", 0, 7},
	{"app_spans_r30", 0, 30},
	{"app_spans_r90", 0, 90},
	{"app_metrics_r7", 0, 7},
	{"app_metrics_r30", 0, 30},
	{"app_metrics_r90", 0, 90},
	{"app_profiles_r7", 0, 7},
	{"app_profiles_r30", 0, 30},
	{"app_profiles_r90", 0, 90},
	{"app_issue_installations", 8, 90},
}

// daysAhead is how many future days get a partition; fewer than minAhead is an error.
const (
	daysAhead = 14
	minAhead  = 3
)

// partitions creates the missing day partitions and drops expired ones. It
// runs as pp_owner from a host timer, never inside a transaction, because
// DETACH ... CONCURRENTLY can't run in one. Each new partition gets forced RLS
// and no grants: runtime roles reach rows only through the parent's policies.
func partitions(ctx context.Context, db *sql.DB, now time.Time) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "SET lock_timeout = '5s'"); err != nil {
		return err
	}
	today := now.UTC().Truncate(24 * time.Hour)
	for _, t := range dayTables {
		existing, err := children(ctx, conn, t.parent)
		if err != nil {
			return err
		}
		for d := -t.back; d <= daysAhead; d++ {
			day := today.AddDate(0, 0, d)
			name := t.parent + "_" + day.Format("20060102")
			if _, ok := existing[name]; ok {
				continue
			}
			for _, stmt := range []string{
				fmt.Sprintf("CREATE TABLE %s PARTITION OF %s FOR VALUES FROM ('%s') TO ('%s')", name, t.parent, day.Format(time.DateOnly), day.AddDate(0, 0, 1).Format(time.DateOnly)),
				fmt.Sprintf("ALTER TABLE %s ENABLE ROW LEVEL SECURITY", name),
				fmt.Sprintf("ALTER TABLE %s FORCE ROW LEVEL SECURITY", name),
			} {
				if _, err := conn.ExecContext(ctx, stmt); err != nil {
					return fmt.Errorf("create %s: %w", name, err)
				}
			}
			fmt.Printf("created %s\n", name)
		}
		cutoff := today.AddDate(0, 0, -t.keep)
		for name, pending := range existing {
			day, err := time.Parse("20060102", strings.TrimPrefix(name, t.parent+"_"))
			if err != nil || !day.Before(cutoff) {
				continue
			}
			detach := fmt.Sprintf("ALTER TABLE %s DETACH PARTITION %s CONCURRENTLY", t.parent, name)
			if pending {
				detach = fmt.Sprintf("ALTER TABLE %s DETACH PARTITION %s FINALIZE", t.parent, name)
			}
			if _, err := conn.ExecContext(ctx, detach); err != nil {
				return fmt.Errorf("detach %s: %w", name, err)
			}
			if _, err := conn.ExecContext(ctx, "DROP TABLE "+name); err != nil {
				return fmt.Errorf("drop %s: %w", name, err)
			}
			fmt.Printf("dropped %s\n", name)
		}
		var ahead int
		if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid
			WHERE i.inhparent = $1::regclass AND NOT i.inhdetachpending AND c.relname > $2`, t.parent, t.parent+"_"+today.Format("20060102")).Scan(&ahead); err != nil {
			return err
		}
		if ahead < minAhead {
			return fmt.Errorf("%s has %d future day partitions, want at least %d", t.parent, ahead, minAhead)
		}
	}
	return nil
}

// children maps each partition of parent to whether a concurrent detach of it is still pending.
func children(ctx context.Context, conn *sql.Conn, parent string) (map[string]bool, error) {
	rows, err := conn.QueryContext(ctx, `SELECT c.relname, i.inhdetachpending FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid
		WHERE i.inhparent = $1::regclass`, parent)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var name string
		var pending bool
		if err := rows.Scan(&name, &pending); err != nil {
			return nil, err
		}
		out[name] = pending
	}
	return out, rows.Err()
}
