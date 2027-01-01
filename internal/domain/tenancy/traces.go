package tenancy

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"math"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// maxTraceSpans is the most spans GetTrace returns (ADR-0045).
const maxTraceSpans = 1000

var traceIDPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

// TraceSpan is one span of a trace.
type TraceSpan struct {
	ID                                 uuid.UUID
	Time                               time.Time
	SpanID, ParentSpanID               string
	Op, Description, Status            string
	DurationMs                         int64
	Screen, Platform, Channel          string
	AppVersion, AppBuild, Installation string
	// Data holds the span's known data members; Device the batch's device members.
	Data, Device map[string]any
}

// TraceError is a kept error in a trace, with its issue.
type TraceError struct {
	ID            uuid.UUID
	Time          time.Time
	SpanID        string
	IssueNumber   int
	Type, Message string
}

// Trace is what GetTrace returns: spans earliest first, the kept errors and log lines in it.
type Trace struct {
	Spans  []TraceSpan
	Errors []TraceError
	Logs   []LogRecord
	// Truncated says there were more than maxTraceSpans spans.
	Truncated bool
}

// GetTrace returns one trace of an app: its spans (at most 1,000), its kept
// errors with their issue numbers (at most 100) and its log lines (at most
// 200). An unknown trace is empty, not an error: an unsampled trace still
// names its errors.
func (s *Service) GetTrace(ctx context.Context, a Actor, orgID, appID uuid.UUID, traceID string) (Trace, error) {
	if !traceIDPattern.MatchString(traceID) {
		return Trace{}, fmt.Errorf("%w: a trace ID is 32 lowercase hexadecimal characters", ErrInvalidArgument)
	}
	var out Trace
	err := s.as(ctx, a, orgID, needMonitoringRead, "monitoring.trace", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		spans, err := q.TraceSpans(ctx, tenantstore.TraceSpansParams{OrgID: orgID, AppID: appID, TraceID: traceID, MaxRows: maxTraceSpans + 1})
		if err != nil {
			return fmt.Errorf("trace spans: %w", err)
		}
		if len(spans) > maxTraceSpans {
			spans, out.Truncated = spans[:maxTraceSpans], true
		}
		for _, r := range spans {
			sp := TraceSpan{ID: r.ID, Time: r.OccurredAt.Time, SpanID: r.SpanID, ParentSpanID: r.ParentSpanID.String, Op: r.Op, Description: r.Description,
				Status: r.Status, DurationMs: int64(r.DurationMs), Screen: r.Screen.String, Platform: r.Platform, Channel: r.Channel.String,
				AppVersion: r.AppVersion, AppBuild: r.AppBuild, Installation: shortID(r.InstallationHash)}
			if len(r.Data) > 0 {
				if err := json.Unmarshal(r.Data, &sp.Data); err != nil {
					return fmt.Errorf("span %s: %w", r.ID, err)
				}
			}
			if err := json.Unmarshal(r.Device, &sp.Device); err != nil {
				return fmt.Errorf("span %s: %w", r.ID, err)
			}
			out.Spans = append(out.Spans, sp)
		}
		errs, err := q.TraceErrors(ctx, tenantstore.TraceErrorsParams{OrgID: orgID, AppID: appID, TraceID: pgtype.Text{String: traceID, Valid: true}})
		if err != nil {
			return fmt.Errorf("trace errors: %w", err)
		}
		for _, r := range errs {
			out.Errors = append(out.Errors, TraceError{ID: r.ID, Time: r.OccurredAt.Time, SpanID: r.SpanID.String, IssueNumber: int(r.Number), Type: r.Type, Message: r.Message})
		}
		logs, err := q.TraceLogs(ctx, tenantstore.TraceLogsParams{OrgID: orgID, AppID: appID, TraceID: pgtype.Text{String: traceID, Valid: true}})
		if err != nil {
			return fmt.Errorf("trace logs: %w", err)
		}
		for _, r := range logs {
			l, err := logFromRow(logRow(r))
			if err != nil {
				return err
			}
			out.Logs = append(out.Logs, l)
		}
		return nil
	})
	return out, err
}

// SetTraceSampleRate sets the share of traces an app's devices send, 0 to 1;
// 0 turns tracing off. Owners and admins; audited as monitoring.trace_rate.
func (s *Service) SetTraceSampleRate(ctx context.Context, a Actor, orgID, appID uuid.UUID, rate float64) error {
	if math.IsNaN(rate) || rate < 0 || rate > 1 {
		return fmt.Errorf("%w: a trace sample rate is 0 to 1", ErrInvalidArgument)
	}
	return s.as(ctx, a, orgID, needAppsManage, "monitoring.trace_rate", func(q *tenantstore.Queries, m member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		if err := q.SetTraceSampleRate(ctx, tenantstore.SetTraceSampleRateParams{OrgID: orgID, AppID: appID, TraceSampleRate: float32(rate)}); err != nil {
			return fmt.Errorf("set trace sample rate: %w", err)
		}
		return audit(ctx, q, m, "monitoring.trace_rate", "success", "app", appID)
	})
}
