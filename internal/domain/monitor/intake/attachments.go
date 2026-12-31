package intake

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/platform/db"
	"github.com/sohantalukder/patchpilot/internal/store/ingeststore"
)

// slot is an upload slot opened for an accepted error's screenshot.
type slot struct {
	ID      uuid.UUID `json:"id"`
	ErrorID uuid.UUID `json:"error_id"`
	Width   int       `json:"width"`
	Height  int       `json:"height"`
}

// Upload outcomes besides success.
var (
	ErrNotJPEG       = errors.New("monitor: attachment is not a JPEG")
	ErrNoSlot        = errors.New("monitor: no open slot for this attachment")
	ErrAttachRefused = errors.New("monitor: attachments are off for this app or its cap is spent")
)

// jpegMagic starts every JPEG file (SOI and the first marker's prefix).
var jpegMagic = []byte{0xFF, 0xD8, 0xFF}

// Attach fills the open slot for attachment id of the installation that
// token names with body. The worker draws the image again before it is stored.
func (s *Service) Attach(ctx context.Context, token string, id uuid.UUID, body []byte) error {
	now := s.now().UTC()
	t, ok := s.keys.Parse(token, now)
	if !ok {
		return ErrNoToken
	}
	if !bytes.HasPrefix(body, jpegMagic) {
		return ErrNotJPEG
	}
	err := db.InTenantTx(ctx, s.pool, t.Org, func(tx pgx.Tx) error {
		q := ingeststore.New(tx)
		live, err := q.AppNotDeleted(ctx, ingeststore.AppNotDeletedParams{OrgID: t.Org, AppID: t.App})
		if err != nil || !live {
			return cmp.Or(err, ErrAttachRefused)
		}
		a, err := settings(ctx, q, t.Org, t.App)
		if err != nil {
			return err
		}
		if a.monitoring != On || !a.capture.Screenshot {
			return ErrAttachRefused
		}
		used, err := q.AttachmentBytesSince(ctx, ingeststore.AttachmentBytesSinceParams{OrgID: t.Org, AppID: t.App,
			Since: pgtype.Timestamptz{Time: now.Add(-monitor.AttachmentWindow), Valid: true}})
		if err != nil {
			return err
		}
		if used+int64(len(body)) > monitor.AttachmentCap {
			return ErrAttachRefused
		}
		_, err = q.FillAttachment(ctx, ingeststore.FillAttachmentParams{Raw: body, OrgID: t.Org, AppID: t.App, ID: id,
			InstallationHash: s.keys.InstallationHash(t.Org, t.Installation)})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoSlot
		}
		return err
	})
	if err != nil && !errors.Is(err, ErrNoSlot) && !errors.Is(err, ErrAttachRefused) {
		return fmt.Errorf("monitor attach: %w", err)
	}
	return err
}
