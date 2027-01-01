package monitor

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// PartitionedByDay are the parents cmd/migrate's partitions command keeps
// day partitions for (ADR-0036 §15); its test checks both lists agree.
var PartitionedByDay = []string{"monitor_record_ids", "app_sessions", "app_log_records_r7", "app_log_records_r30", "app_log_records_r90",
	"app_error_events_r7", "app_error_events_r30", "app_error_events_r90", "app_spans_r7", "app_spans_r30", "app_spans_r90",
	"app_metrics_r7", "app_metrics_r30", "app_metrics_r90",
	"app_profiles_r7", "app_profiles_r30", "app_profiles_r90", "app_issue_installations"}

type partitionCollector struct {
	pool  *pgxpool.Pool
	ahead *prometheus.Desc
}

// PartitionCollector reports patchpilot_monitor_partition_days_ahead per
// table: the newest day partition minus today (UTC), or -1 when the table has
// none. Inserts for a day without a partition fail, so the alert fires below 3.
// It reads only the system catalogs, which every role can.
func PartitionCollector(pool *pgxpool.Pool) prometheus.Collector {
	return &partitionCollector{pool: pool, ahead: prometheus.NewDesc("patchpilot_monitor_partition_days_ahead",
		"Days ahead of today (UTC) that the newest day partition covers; -1 when there is none.", []string{"table"}, nil)}
}

func (c *partitionCollector) Describe(ch chan<- *prometheus.Desc) { ch <- c.ahead }

func (c *partitionCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	rows, err := c.pool.Query(ctx, `
		SELECT t.parent, coalesce(max(to_date(right(k.relname, 8), 'YYYYMMDD')) - (now() AT TIME ZONE 'UTC')::date, -1)
		FROM unnest($1::text[]) AS t(parent)
		LEFT JOIN pg_class p ON p.relname = t.parent AND p.relnamespace = 'public'::regnamespace
		LEFT JOIN pg_inherits i ON i.inhparent = p.oid
		LEFT JOIN pg_class k ON k.oid = i.inhrelid AND k.relname ~ '_[0-9]{8}$'
		GROUP BY t.parent`, PartitionedByDay)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var table string
		var days int
		if rows.Scan(&table, &days) == nil {
			ch <- prometheus.MustNewConstMetric(c.ahead, prometheus.GaugeValue, float64(days), table)
		}
	}
}
