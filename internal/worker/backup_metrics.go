package worker

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// backupCollector reports when the newest backup finished (ADR-0032), from
// ops.backup_runs, which the backup job writes after a successful run.
type backupCollector struct {
	pool *pgxpool.Pool
	last *prometheus.Desc
}

// BackupCollector reports patchpilot_backup_last_success_timestamp_seconds;
// nothing at all when no backup has ever run, which BackupMissing treats as missing.
func BackupCollector(pool *pgxpool.Pool) prometheus.Collector {
	return &backupCollector{pool: pool, last: prometheus.NewDesc("patchpilot_backup_last_success_timestamp_seconds",
		"When the newest successful backup finished, Unix seconds.", nil, nil)}
}

func (c *backupCollector) Describe(ch chan<- *prometheus.Desc) { ch <- c.last }

func (c *backupCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var last *time.Time
	if err := c.pool.QueryRow(ctx, "SELECT max(finished_at) FROM ops.backup_runs").Scan(&last); err != nil || last == nil {
		return
	}
	ch <- prometheus.MustNewConstMetric(c.last, prometheus.GaugeValue, float64(last.Unix()))
}
