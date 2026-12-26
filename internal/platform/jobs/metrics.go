package jobs

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// queueCollector counts River jobs by state at scrape time, so the backlog and
// failed jobs can alert (P12). One indexed GROUP BY with a short timeout.
type queueCollector struct {
	pool *pgxpool.Pool
	jobs *prometheus.Desc
	up   *prometheus.Desc
}

// QueueCollector reports patchpilot_jobs{state} from the River job table.
func QueueCollector(pool *pgxpool.Pool) prometheus.Collector {
	return &queueCollector{
		pool: pool,
		jobs: prometheus.NewDesc("patchpilot_jobs", "River jobs by state.", []string{"state"}, nil),
		up:   prometheus.NewDesc("patchpilot_jobs_scrape_ok", "1 if the job counts could be read.", nil, nil),
	}
}

func (c *queueCollector) Describe(ch chan<- *prometheus.Desc) { ch <- c.jobs; ch <- c.up }

func (c *queueCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	rows, err := c.pool.Query(ctx, "SELECT state::text, count(*) FROM "+Schema+".river_job GROUP BY state")
	ok := 0.0
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var state string
			var n int64
			if rows.Scan(&state, &n) == nil {
				ch <- prometheus.MustNewConstMetric(c.jobs, prometheus.GaugeValue, float64(n), state)
			}
		}
		if rows.Err() == nil {
			ok = 1
		}
	}
	ch <- prometheus.MustNewConstMetric(c.up, prometheus.GaugeValue, ok)
}
