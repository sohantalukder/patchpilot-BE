package worker

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/sohantalukder/patchpilot/internal/platform/opslog"
	"github.com/sohantalukder/patchpilot/internal/store/workerstore"
)

// OpsRetentionArgs deletes request and app logs older than 14 days and
// crashes older than 90 (ADR-0022 §8).
type OpsRetentionArgs struct{}

// Kind names the job.
func (OpsRetentionArgs) Kind() string { return "ops_retention" }

type opsRetentionWorker struct {
	river.WorkerDefaults[OpsRetentionArgs]
	pool *pgxpool.Pool
	log  *slog.Logger
}

func (w *opsRetentionWorker) Work(ctx context.Context, _ *river.Job[OpsRetentionArgs]) error {
	q := workerstore.New(w.pool)
	var total int64
	for _, del := range []func(context.Context) (int64, error){q.DeleteExpiredRequestLogs, q.DeleteExpiredAppLogs, q.DeleteExpiredCrashes} {
		for {
			n, err := del(ctx)
			if err != nil {
				return fmt.Errorf("ops retention: %w", err)
			}
			total += n
			if n == 0 {
				break
			}
		}
	}
	w.log.InfoContext(ctx, "ops retention", "deleted", total)
	return nil
}

// panicRecorder keeps job panics in ops.crashes; River still records the
// error on the job and retries it as usual.
type panicRecorder struct{ ops *opslog.Sink }

func (p panicRecorder) HandleError(context.Context, *rivertype.JobRow, error) *river.ErrorHandlerResult {
	return nil
}

func (p panicRecorder) HandlePanic(_ context.Context, job *rivertype.JobRow, panicVal any, trace string) *river.ErrorHandlerResult {
	p.ops.Crash(opslog.Crash{At: time.Now(), Source: opslog.SourceWorker, Message: fmt.Sprintf("%s: %v", job.Kind, panicVal), Stack: trace})
	return nil
}
