package worker

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/platform/objstore"
	"github.com/sohantalukder/patchpilot/internal/store/workerstore"
)

// screenshotBatch is how many screenshots one run handles per organization.
const screenshotBatch = 20

type screenshotWorker struct {
	river.WorkerDefaults[monitor.ScreenshotsArgs]
	pool    *pgxpool.Pool
	monitor *objstore.Store
	log     *slog.Logger
}

func (w *screenshotWorker) Work(ctx context.Context, _ *river.Job[monitor.ScreenshotsArgs]) error {
	_, err := StoreScreenshots(ctx, w.pool, w.monitor, w.log)
	return err
}

// StoreScreenshots draws uploaded screenshots again and stores them in the
// monitoring bucket, rejecting any that fail, and deletes purged ones from
// the bucket and the database (monitor-v1 "Screenshots"). It returns how
// many it handled. The periodic job and tests call it.
func StoreScreenshots(ctx context.Context, pool *pgxpool.Pool, mon *objstore.Store, log *slog.Logger) (int, error) {
	orgs, err := workerstore.New(pool).AttachmentOrgs(ctx, 100)
	if err != nil {
		return 0, fmt.Errorf("screenshot orgs: %w", err)
	}
	n := 0
	for _, org := range orgs {
		err := inTenant(ctx, pool, org, func(q *workerstore.Queries) error {
			rows, err := q.ClaimAttachments(ctx, workerstore.ClaimAttachmentsParams{OrgID: org, MaxRows: screenshotBatch})
			if err != nil {
				return err
			}
			for _, r := range rows {
				key := monitor.AttachmentKey(org, r.AppID, r.ID, r.Kind)
				if r.State == "purging" {
					if err := mon.DeleteMonitor(ctx, key); err != nil {
						return err
					}
					if err := q.DeleteAttachment(ctx, workerstore.DeleteAttachmentParams{OrgID: org, AppID: r.AppID, ID: r.ID}); err != nil {
						return err
					}
					n++
					continue
				}
				done := workerstore.FinishAttachmentParams{OrgID: org, AppID: r.AppID, ID: r.ID, State: "ready"}
				img, err := reencode(r)
				if err != nil {
					log.Info("screenshot rejected", "app_id", r.AppID, "id", r.ID, "reason", err.Error())
					done.State, done.RejectReason = "rejected", pgtype.Text{String: err.Error(), Valid: true}
				} else {
					if err := mon.PutMonitor(ctx, key, img); err != nil {
						return err
					}
					done.SizeBytes = int32(len(img))
				}
				if err := q.FinishAttachment(ctx, done); err != nil {
					return err
				}
				n++
			}
			return nil
		})
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// reencode draws an uploaded screenshot, or each frame of a bundle, again.
func reencode(r workerstore.ClaimAttachmentsRow) ([]byte, error) {
	if r.Kind == monitor.KindFile {
		return monitor.CleanFile(r.ContentType.String, r.Raw)
	}
	if r.Kind != monitor.KindFrames && r.Kind != monitor.KindReplay {
		return monitor.ReencodeScreenshot(r.Raw, int(r.Width.Int32), int(r.Height.Int32))
	}
	var sizes [][2]int
	if err := json.Unmarshal(r.FrameSizes, &sizes); err != nil {
		return nil, err
	}
	return monitor.ReencodeFrames(r.Raw, sizes)
}

// purgeScreenshots deletes the stored screenshots of an organization, or of
// one app when app is set, before their rows are purged. Missing objects are fine.
func purgeScreenshots(ctx context.Context, pool *pgxpool.Pool, mon *objstore.Store, org uuid.UUID, app uuid.NullUUID) error {
	var rows []workerstore.AttachmentKeysRow
	if err := inTenant(ctx, pool, org, func(q *workerstore.Queries) error {
		var err error
		rows, err = q.AttachmentKeys(ctx, workerstore.AttachmentKeysParams{OrgID: org, AppID: app})
		return err
	}); err != nil {
		return fmt.Errorf("screenshot keys: %w", err)
	}
	for _, r := range rows {
		if err := mon.DeleteMonitor(ctx, monitor.AttachmentKey(org, r.AppID, r.ID, r.Kind)); err != nil {
			return err
		}
	}
	return nil
}

// expireScreenshots marks screenshots past 14 days, and slots past their 7, for deletion.
func expireScreenshots(ctx context.Context, pool *pgxpool.Pool) error {
	orgs, err := workerstore.New(pool).ExpiredAttachmentOrgs(ctx)
	if err != nil {
		return err
	}
	for _, org := range orgs {
		if err := inTenant(ctx, pool, org, func(q *workerstore.Queries) error {
			_, err := q.PurgeExpiredAttachments(ctx, org)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}
