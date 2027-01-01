package tenancy

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/store/tenantstore"
)

// LogRecord is one log line an app sent (monitor-v1 "Log").
type LogRecord struct {
	ID, SessionID                      uuid.UUID
	Time                               time.Time
	Severity, Logger, Body, Screen     string
	Installation, Platform             string
	SDK, AppVersion, AppBuild, Channel string
	Verified, Debug, Truncated         bool
	// TraceID and SpanID name the span open when it was written; empty outside a trace.
	TraceID, SpanID string
	// Attributes and Device hold strings, finite numbers and booleans.
	Attributes, Device map[string]any
}

// logRow is a log record as both log queries return it.
type logRow = tenantstore.ListLogsRow

func logFromRow(r logRow) (LogRecord, error) {
	out := LogRecord{ID: r.ID, SessionID: r.SessionID, Time: r.OccurredAt.Time, Severity: r.Severity, Logger: r.Logger.String, Body: r.Body,
		Screen: r.Screen.String, Installation: shortID(r.InstallationHash), Platform: r.Platform, SDK: r.SdkName + " " + r.SdkVersion,
		AppVersion: r.AppVersion, AppBuild: r.AppBuild, Channel: r.Channel.String, Verified: r.Verified, Debug: r.Debug, Truncated: r.Truncated,
		TraceID: r.TraceID.String, SpanID: r.SpanID.String}
	var errs []error
	if len(r.Attributes) > 0 {
		errs = append(errs, json.Unmarshal(r.Attributes, &out.Attributes))
	}
	errs = append(errs, json.Unmarshal(r.Device, &out.Device))
	if err := errors.Join(errs...); err != nil {
		return out, fmt.Errorf("log %s: %w", r.ID, err)
	}
	return out, nil
}

// ListLogs returns a page of an app's log records in the period (1 to 90
// days, default 1), newest first, narrowed by a Logs query (ADR-0044).
func (s *Service) ListLogs(ctx context.Context, a Actor, orgID, appID uuid.UUID, days int, query string, p paging.Request) ([]LogRecord, string, error) {
	if days == 0 {
		days = 1
	}
	since, err := issueSince(days)
	if err != nil {
		return nil, "", err
	}
	terms, err := parseLogQuery(query)
	if err != nil {
		return nil, "", err
	}
	afterTime, afterID, cursorErr := paging.TimeArgs(p.Token)
	size, _, err := checkPage(p, 200, cursorErr)
	if err != nil {
		return nil, "", err
	}
	var out []LogRecord
	var next string
	err = s.as(ctx, a, orgID, needMonitoringRead, "monitoring.logs", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.ListLogs(ctx, tenantstore.ListLogsParams{OrgID: orgID, AppID: appID, Since: pgtype.Timestamptz{Time: since, Valid: true},
			AfterTime: afterTime, AfterID: afterID, Terms: termsJSON(terms), MaxRows: size + 1})
		if err != nil {
			return fmt.Errorf("list logs: %w", err)
		}
		rows, next = paging.Trim(rows, size, func(r tenantstore.ListLogsRow) string { return paging.TimeToken(r.OccurredAt.Time, r.ID) })
		for _, r := range rows {
			l, err := logFromRow(r)
			if err != nil {
				return err
			}
			out = append(out, l)
		}
		return nil
	})
	return out, next, err
}

// EventLogs returns the log records of a kept error's session from 15
// minutes before the error to a minute after, newest first, at most 200.
func (s *Service) EventLogs(ctx context.Context, a Actor, orgID, appID uuid.UUID, number int, eventID uuid.UUID) ([]LogRecord, error) {
	if number < 1 {
		return nil, fmt.Errorf("%w: an issue number is 1 or more", ErrInvalidArgument)
	}
	var out []LogRecord
	err := s.as(ctx, a, orgID, needMonitoringRead, "monitoring.logs", func(q *tenantstore.Queries, _ member) error {
		if _, err := loadApp(ctx, q, orgID, appID); err != nil {
			return err
		}
		rows, err := q.EventLogs(ctx, tenantstore.EventLogsParams{OrgID: orgID, AppID: appID, Number: int32(number), EventID: eventID})
		if err != nil {
			return fmt.Errorf("event logs: %w", err)
		}
		for _, r := range rows {
			l, err := logFromRow(logRow(r))
			if err != nil {
				return err
			}
			out = append(out, l)
		}
		return nil
	})
	return out, err
}
