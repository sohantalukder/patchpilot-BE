package tenancy

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// SetReplaySampleRate sets the share of sessions devices record for replay, 0 to 1 (ADR-0056 §1). Owners and admins;
// audited.
func (s *Service) SetReplaySampleRate(ctx context.Context, a Actor, orgID, appID uuid.UUID, rate float64) error {
	if math.IsNaN(rate) || rate < 0 || rate > 1 {
		return fmt.Errorf("%w: a replay sample rate is 0 to 1", ErrInvalidArgument)
	}
	return s.as(ctx, a, orgID, needAppsManage, "monitoring.replay_rate", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		if err := q.SetReplaySampleRate(ctx, tenantstore.SetReplaySampleRateParams{OrgID: orgID, AppID: appID, ReplaySampleRate: float32(rate)}); err != nil {
			return fmt.Errorf("set replay sample rate: %w", err)
		}
		return audit(ctx, q, m, "monitoring.replay_rate", "success", "app", appID)
	})
}

// Replay is a recorded session: its first and last segment's times, how many segments are stored, its build while the
// session row is kept, and how many errors it had.
type Replay struct {
	SessionID                      uuid.UUID
	FirstAt, LastAt                time.Time
	Segments, Errors               int
	AppVersion, AppBuild, Platform string
}

// ListReplays returns an app's recorded sessions, newest first, at most 100.
func (s *Service) ListReplays(ctx context.Context, a Actor, orgID, appID uuid.UUID) ([]Replay, error) {
	var out []Replay
	err := s.as(ctx, a, orgID, needMonitoringRead, "monitoring.replays", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.ListReplays(ctx, tenantstore.ListReplaysParams{OrgID: orgID, AppID: appID})
		if err != nil {
			return fmt.Errorf("replays: %w", err)
		}
		for _, r := range rows {
			out = append(out, Replay{SessionID: r.SessionID, FirstAt: r.FirstAt.Time, LastAt: r.LastAt.Time, Segments: int(r.Ready), Errors: int(r.Errors),
				AppVersion: r.AppVersion, AppBuild: r.AppBuild, Platform: r.Platform})
		}
		return nil
	})
	return out, err
}

// ReplaySegment is one stored segment: its time and each frame's milliseconds before it.
type ReplaySegment struct {
	ID         uuid.UUID
	Segment    int
	At         time.Time
	FrameTimes []int
}

// SessionError is an error of a recorded session, for the player's timeline.
type SessionError struct {
	At     time.Time
	Number int32
	Type   string
}

// GetReplay returns a recorded session's stored segments and its errors.
func (s *Service) GetReplay(ctx context.Context, a Actor, orgID, appID, sessionID uuid.UUID) ([]ReplaySegment, []SessionError, error) {
	var segs []ReplaySegment
	var errs []SessionError
	err := s.as(ctx, a, orgID, needMonitoringRead, "monitoring.replay", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.ReplaySegments(ctx, tenantstore.ReplaySegmentsParams{OrgID: orgID, AppID: appID, SessionID: uuid.NullUUID{UUID: sessionID, Valid: true}})
		if err != nil {
			return fmt.Errorf("replay segments: %w", err)
		}
		if len(rows) == 0 {
			return fmt.Errorf("%w: no replay of this session is stored", ErrNotFound)
		}
		for _, r := range rows {
			seg := ReplaySegment{ID: r.ID, Segment: int(r.Segment.Int32), At: r.SegmentAt.Time}
			if err := json.Unmarshal(r.FrameTimes, &seg.FrameTimes); err != nil {
				return err
			}
			segs = append(segs, seg)
		}
		evs, err := q.SessionErrors(ctx, tenantstore.SessionErrorsParams{OrgID: orgID, AppID: appID, SessionID: sessionID})
		if err != nil {
			return fmt.Errorf("session errors: %w", err)
		}
		for _, e := range evs {
			errs = append(errs, SessionError{At: e.OccurredAt.Time, Number: e.Number, Type: e.Type})
		}
		return nil
	})
	return segs, errs, err
}

// GetReplayFrames returns a stored segment's JPEGs, oldest first. It needs monitoring.sensitive and is audited.
func (s *Service) GetReplayFrames(ctx context.Context, a Actor, orgID, appID, id uuid.UUID) ([][]byte, error) {
	b, err := s.readAttachment(ctx, a, orgID, appID, id, monitor.KindReplay, 2*monitor.MaxFramesBody)
	if err != nil {
		return nil, err
	}
	return monitor.SplitFrames(b)
}
