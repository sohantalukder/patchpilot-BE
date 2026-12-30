package delivery

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/platform/db"
	"github.com/sohantalukder/patchpilot/internal/store/deliverystore"
)

// Batch limits (ADR-0017 §1–§2).
const (
	MaxBatchEvents = 100
	MaxEventAge    = 7 * 24 * time.Hour
)

// Event types and, per type, the error codes a device may send.
var eventErrors = map[string]map[string]bool{
	"session_start":          nil,
	"update_downloaded":      nil,
	"update_download_failed": {"digest": true, "storage": true, "url": true, "parse": true, "network": true},
	"update_started":         nil,
	"update_healthy":         nil,
	"update_rolled_back":     {"unhealthy": true, "files_changed": true},
}

// Batch is one installation's events for one app runtime and channel. RuntimeID is uuid.Nil for a data SDK
// batch, which holds only session_start events (ADR-0039).
type Batch struct {
	OrgID, AppID, RuntimeID uuid.UUID
	Platform, Channel       string
	InstallationID          string
	// OSVersion (major.minor) and SDKVersion are optional; "" when the SDK doesn't send them.
	OSVersion, SDKVersion string
	// AppVersion is the store build's version the data SDKs send; "" when absent.
	AppVersion string
	// Country is the ISO code the server looked the client address up as, "" when unknown. It is stored only
	// when the app records country (apps.record_country); the address itself never leaves memory.
	Country string
	Events  []Event
}

// Event is one device event. UpdateID is uuid.Nil for a session on the embedded bundle.
type Event struct {
	ID       uuid.UUID
	Type     string
	Time     time.Time
	UpdateID uuid.UUID
	Error    string
}

// ValidEvent reports whether e has a known type, an update ID where the type
// needs one, and an error code from the type's list exactly when it has one.
func ValidEvent(e Event) bool {
	codes, ok := eventErrors[e.Type]
	if !ok || e.ID == uuid.Nil {
		return false
	}
	if e.Type != "session_start" && e.UpdateID == uuid.Nil {
		return false
	}
	if codes == nil {
		return e.Error == ""
	}
	return codes[e.Error]
}

// eventTime clamps a device time ahead of now to now and reports false for
// one too old to count.
func eventTime(t, now time.Time) (time.Time, bool) {
	if t.After(now) {
		return now, true
	}
	return t, !t.Before(now.Add(-MaxEventAge))
}

// Record stores a batch of events and returns how many were new. A runtime
// that isn't this app's on this platform, or no runtime for an app without
// this platform, stores nothing and is not an error, so a caller can't probe
// which IDs exist. Events must already pass ValidEvent, and a batch without a
// runtime must hold only session_start events.
func (s *Service) Record(ctx context.Context, b Batch) (int64, error) {
	now := s.now()
	p := deliverystore.InsertEventsParams{
		OrgID: b.OrgID, AppID: b.AppID, InstallationID: b.InstallationID, Platform: b.Platform, Channel: b.Channel,
		RuntimeID: uuid.NullUUID{UUID: b.RuntimeID, Valid: b.RuntimeID != uuid.Nil}, AppVersion: pgtype.Text{String: b.AppVersion, Valid: b.AppVersion != ""},
		OsVersion: pgtype.Text{String: b.OSVersion, Valid: b.OSVersion != ""}, SdkVersion: pgtype.Text{String: b.SDKVersion, Valid: b.SDKVersion != ""},
		Country: pgtype.Text{String: b.Country, Valid: b.Country != ""},
	}
	for _, e := range b.Events {
		t, ok := eventTime(e.Time, now)
		if !ok {
			continue
		}
		upd := ""
		if e.UpdateID != uuid.Nil {
			upd = e.UpdateID.String()
		}
		p.EventIds = append(p.EventIds, e.ID)
		p.Types = append(p.Types, e.Type)
		p.UpdateIds = append(p.UpdateIds, upd)
		p.Errors = append(p.Errors, e.Error)
		p.Occurred = append(p.Occurred, pgtype.Timestamptz{Time: t, Valid: true})
	}
	if len(p.EventIds) == 0 {
		return 0, nil
	}
	var n int64
	err := db.InTenantTx(ctx, s.pool, b.OrgID, func(tx pgx.Tx) error {
		q := deliverystore.New(tx)
		var ok bool
		var err error
		if b.RuntimeID == uuid.Nil {
			ok, err = q.AppPlatformExists(ctx, deliverystore.AppPlatformExistsParams{OrgID: b.OrgID, AppID: b.AppID, Platform: b.Platform})
		} else {
			ok, err = q.RuntimeExists(ctx, deliverystore.RuntimeExistsParams{OrgID: b.OrgID, AppID: b.AppID, Platform: b.Platform, RuntimeID: b.RuntimeID})
		}
		if err != nil || !ok {
			return err
		}
		n, err = q.InsertEvents(ctx, p)
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("record events: %w", err)
	}
	return n, nil
}
