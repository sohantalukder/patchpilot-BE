package intake

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/platform/db"
	"github.com/sohantalukder/patchpilot/internal/store/ingeststore"
)

// slot is an upload slot opened for an accepted error's screenshot, frames
// or OS report. A frames slot's size is its largest frame's, and FrameSizes
// names each frame; a report slot has no size.
type slot struct {
	ID         uuid.UUID `json:"id"`
	ErrorID    uuid.UUID `json:"error_id"`
	Kind       string    `json:"kind"`
	Width      int       `json:"width,omitzero"`
	Height     int       `json:"height,omitzero"`
	FrameSizes [][2]int  `json:"frame_sizes,omitzero"`
	// Name and ContentType name a file the app attached (since S6).
	Name        string `json:"name,omitzero"`
	ContentType string `json:"content_type,omitzero"`
	// SessionID, Segment and SegmentAt place a replay segment (since S10).
	SessionID  uuid.UUID `json:"session_id,omitzero"`
	Segment    *int      `json:"segment,omitzero"`
	SegmentAt  time.Time `json:"segment_at,omitzero"`
	FrameTimes []int     `json:"frame_times,omitzero"`
}

func framesSlot(errorID uuid.UUID, f *monitor.Frames) slot {
	s := slot{ID: f.ID, ErrorID: errorID, Kind: monitor.KindFrames}
	for _, it := range f.Items {
		s.Width, s.Height = max(s.Width, it.Width), max(s.Height, it.Height)
		s.FrameSizes = append(s.FrameSizes, [2]int{it.Width, it.Height})
	}
	return s
}

// Upload outcomes besides success.
var (
	ErrNotJPEG       = errors.New("monitor: attachment is not a JPEG")
	ErrNoSlot        = errors.New("monitor: no open slot for this attachment")
	ErrAttachRefused = errors.New("monitor: attachments are off for this app or its cap is spent")
)

// jpegMagic starts every JPEG file (SOI and the first marker's prefix).
var jpegMagic = []byte{0xFF, 0xD8, 0xFF}

// Attach fills the open slot of kind (monitor.KindScreenshot, KindFrames,
// KindANR or KindTombstone) for attachment id of the installation that token
// names with body. The worker draws every image again before it is stored,
// and parses a report while it groups the report's error. A report is taken
// whatever the capture options say and doesn't count against the cap.
func (s *Service) Attach(ctx context.Context, token string, id uuid.UUID, kind string, body []byte) error {
	now := s.now().UTC()
	t, ok := s.keys.Parse(token, now)
	if !ok {
		return ErrNoToken
	}
	report := kind == monitor.KindANR || kind == monitor.KindTombstone
	file := kind == monitor.KindFile
	if file && len(body) > monitor.MaxFileBytes {
		return ErrNotJPEG
	}
	first := body
	if kind == monitor.KindFrames || kind == monitor.KindReplay {
		if len(body) < 4 {
			return ErrNotJPEG
		}
		first = body[4:]
	}
	if !report && !file && !bytes.HasPrefix(first, jpegMagic) {
		return ErrNotJPEG
	}
	if len(body) == 0 {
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
		// An app's own files need no capture option; they count toward the cap like screenshots (ADR-0051 §3).
		allowed := map[string]bool{monitor.KindScreenshot: a.capture.Screenshot, monitor.KindFrames: a.capture.Video, monitor.KindFile: true,
			monitor.KindReplay: a.capture.Video && a.capture.Replays > 0}
		if a.monitoring != On || (!report && !allowed[kind]) {
			return ErrAttachRefused
		}
		if kind == monitor.KindReplay {
			plan, _, err := orgPlan(ctx, q, t.Org, now)
			if err != nil {
				return err
			}
			used, err := q.ReplayBytesSince(ctx, ingeststore.ReplayBytesSinceParams{OrgID: t.Org, AppID: t.App,
				Since: pgtype.Timestamptz{Time: now.Add(-monitor.AttachmentWindow), Valid: true}})
			if err != nil {
				return err
			}
			if used+int64(len(body)) > monitor.ReplayCaps[plan] {
				return ErrAttachRefused
			}
		} else if !report {
			used, err := q.AttachmentBytesSince(ctx, ingeststore.AttachmentBytesSinceParams{OrgID: t.Org, AppID: t.App,
				Since: pgtype.Timestamptz{Time: now.Add(-monitor.AttachmentWindow), Valid: true}})
			if err != nil {
				return err
			}
			if used+int64(len(body)) > monitor.AttachmentCap {
				return ErrAttachRefused
			}
		}
		_, err = q.FillAttachment(ctx, ingeststore.FillAttachmentParams{Raw: body, OrgID: t.Org, AppID: t.App, ID: id, Kind: kind,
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
