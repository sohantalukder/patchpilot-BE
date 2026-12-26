package staffroles

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/sohantalukder/patchpilot/internal/platform/paging"
	"github.com/sohantalukder/patchpilot/internal/store/staffstore"
)

// debugReaders read request logs, app logs and crashes (ADR-0022 §7).
var debugReaders = []Role{Security, Operations}

// RequestFilter narrows a request log search; zero fields don't filter.
type RequestFilter struct {
	RequestID, Service, PathContains string
	MinStatus, MaxStatus             int
	OrgID                            uuid.UUID
	Since, Until                     time.Time // default: the last 7 days
	BeforeID                         int64     // for the next page
	Limit                            int       // 1 to 200, default 100
}

// RequestSummary is one search hit.
type RequestSummary struct {
	ID                               int64
	At                               time.Time
	Service, RequestID, Method, Path string
	Status, DurationMS               int
	ActorType                        string
	OrgID                            uuid.UUID
}

// RequestDetail is one request with what was logged and what crashed during it.
type RequestDetail struct {
	RequestSummary
	Query, UserAgent, Headers   string
	ActorID                     uuid.UUID
	RequestBody, ResponseBody   string
	RequestBytes, ResponseBytes int64
	Truncated                   bool
	Logs                        []AppLog
	Crashes                     []CrashRecord
}

// AppLog is one app log line.
type AppLog struct {
	At                      time.Time
	Service, Level, Message string
	Attrs                   string // JSON
}

// CrashRecord is one crash.
type CrashRecord struct {
	ID                                     int64
	At                                     time.Time
	Source, Service, Message, Stack        string
	Fingerprint, RequestID, URL, UserAgent string
	Release                                string
}

// CrashGroup is crashes sharing a fingerprint.
type CrashGroup struct {
	Fingerprint, Source, Service, Message string
	Occurrences                           int64
	FirstSeen, LastSeen                   time.Time
}

// SearchRequests finds request logs, newest first. Audited.
func (s *Service) SearchRequests(ctx context.Context, actor uuid.UUID, f RequestFilter) ([]RequestSummary, error) {
	if f.Limit == 0 {
		f.Limit = 100
	}
	if f.Limit < 1 || f.Limit > 200 {
		return nil, fmt.Errorf("%w: limit must be 1 to 200", ErrInvalidArgument)
	}
	if f.Until.IsZero() {
		f.Until = time.Now().Add(time.Minute)
	}
	if f.Since.IsZero() {
		f.Since = f.Until.Add(-7 * 24 * time.Hour)
	}
	if err := s.requireDebug(ctx, actor, "debug.search"); err != nil {
		return nil, err
	}
	rows, err := staffstore.New(s.pool).StaffSearchRequests(ctx, staffstore.StaffSearchRequestsParams{
		RequestID: text(f.RequestID), Service: text(f.Service), PathContains: text(f.PathContains),
		MinStatus: int4(f.MinStatus), MaxStatus: int4(f.MaxStatus), OrgID: uuid.NullUUID{UUID: f.OrgID, Valid: f.OrgID != uuid.Nil},
		Since: pgtype.Timestamptz{Time: f.Since, Valid: true}, Until: pgtype.Timestamptz{Time: f.Until, Valid: true},
		BeforeID: pgtype.Int8{Int64: f.BeforeID, Valid: f.BeforeID > 0}, MaxRows: int32(f.Limit),
	})
	if err != nil {
		return nil, fmt.Errorf("search requests: %w", err)
	}
	out := make([]RequestSummary, 0, len(rows))
	for _, r := range rows {
		out = append(out, RequestSummary{ID: r.ID, At: r.OccurredAt.Time, Service: r.Service, RequestID: r.RequestID, Method: r.Method, Path: r.Path,
			Status: int(r.Status), DurationMS: int(r.DurationMs), ActorType: r.ActorType, OrgID: r.OrgID.UUID})
	}
	return out, nil
}

// Request returns one request log with its app logs and crashes. Audited.
func (s *Service) Request(ctx context.Context, actor uuid.UUID, id int64) (RequestDetail, error) {
	if err := s.requireDebug(ctx, actor, "debug.request"); err != nil {
		return RequestDetail{}, err
	}
	q := staffstore.New(s.pool)
	r, err := q.StaffGetRequest(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return RequestDetail{}, ErrNotFound
	}
	if err != nil {
		return RequestDetail{}, fmt.Errorf("get request: %w", err)
	}
	d := RequestDetail{RequestSummary: RequestSummary{ID: r.ID, At: r.OccurredAt.Time, Service: r.Service, RequestID: r.RequestID, Method: r.Method,
		Path: r.Path, Status: int(r.Status), DurationMS: int(r.DurationMs), ActorType: r.ActorType, OrgID: r.OrgID.UUID},
		Query: r.Query, UserAgent: r.UserAgent, Headers: r.RequestHeaders, ActorID: r.ActorID.UUID, RequestBody: r.RequestBody,
		ResponseBody: r.ResponseBody, RequestBytes: r.RequestBytes, ResponseBytes: r.ResponseBytes, Truncated: r.Truncated}
	logs, err := q.StaffLogsForRequest(ctx, r.RequestID)
	if err != nil {
		return RequestDetail{}, fmt.Errorf("request logs: %w", err)
	}
	for _, l := range logs {
		d.Logs = append(d.Logs, AppLog{At: l.OccurredAt.Time, Service: l.Service, Level: l.Level, Message: l.Message, Attrs: l.Attrs})
	}
	crashes, err := q.StaffCrashesForRequest(ctx, r.RequestID)
	if err != nil {
		return RequestDetail{}, fmt.Errorf("request crashes: %w", err)
	}
	for _, c := range crashes {
		d.Crashes = append(d.Crashes, CrashRecord{ID: c.ID, At: c.OccurredAt.Time, Source: c.Source, Service: c.Service, Message: c.Message, Stack: c.Stack,
			Fingerprint: c.Fingerprint, RequestID: r.RequestID})
	}
	return d, nil
}

// CrashGroups returns one page of crash groups seen in the last days days (1
// to 90), most recently seen first, and the token for the next page. Audited.
func (s *Service) CrashGroups(ctx context.Context, actor uuid.UUID, days int, p paging.Request) ([]CrashGroup, string, error) {
	if days < 1 || days > 90 {
		return nil, "", fmt.Errorf("%w: days must be 1 to 90", ErrInvalidArgument)
	}
	bt, bk, err := paging.TimeTextArgs(p.Token)
	limit, search, err := checkPage(p, 200, err)
	if err != nil {
		return nil, "", err
	}
	if err := s.requireDebug(ctx, actor, "debug.crashes"); err != nil {
		return nil, "", err
	}
	rows, err := staffstore.New(s.pool).StaffCrashGroups(ctx, staffstore.StaffCrashGroupsParams{
		Since: pgtype.Timestamptz{Time: time.Now().AddDate(0, 0, -days), Valid: true}, BeforeTime: bt, BeforeKey: bk, Search: search, MaxRows: limit + 1})
	if err != nil {
		return nil, "", fmt.Errorf("crash groups: %w", err)
	}
	rows, next := paging.Trim(rows, limit, func(r staffstore.StaffCrashGroupsRow) string {
		return paging.TimeTextToken(r.LastSeen.Time, r.Fingerprint)
	})
	out := make([]CrashGroup, 0, len(rows))
	for _, r := range rows {
		out = append(out, CrashGroup{Fingerprint: r.Fingerprint, Source: r.Source, Service: r.Service, Message: r.Message, Occurrences: r.Occurrences,
			FirstSeen: r.FirstSeen.Time, LastSeen: r.LastSeen.Time})
	}
	return out, next, nil
}

// Crashes returns one page of the crashes with one fingerprint, newest first,
// and the token for the next page. Audited.
func (s *Service) Crashes(ctx context.Context, actor uuid.UUID, fingerprint string, p paging.Request) ([]CrashRecord, string, error) {
	if len(fingerprint) != 16 {
		return nil, "", ErrNotFound
	}
	bid, err := paging.IntArgs(p.Token)
	limit, search, err := checkPage(p, 200, err)
	if err != nil {
		return nil, "", err
	}
	if err := s.requireDebug(ctx, actor, "debug.crashes"); err != nil {
		return nil, "", err
	}
	rows, err := staffstore.New(s.pool).StaffCrashesInGroup(ctx, staffstore.StaffCrashesInGroupParams{Fingerprint: fingerprint, BeforeID: bid, Search: search, MaxRows: limit + 1})
	if err != nil {
		return nil, "", fmt.Errorf("crashes: %w", err)
	}
	rows, next := paging.Trim(rows, limit, func(c staffstore.StaffCrashesInGroupRow) string { return paging.IntToken(c.ID) })
	out := make([]CrashRecord, 0, len(rows))
	for _, c := range rows {
		out = append(out, CrashRecord{ID: c.ID, At: c.OccurredAt.Time, Source: c.Source, Service: c.Service, Message: c.Message, Stack: c.Stack,
			Fingerprint: fingerprint, RequestID: c.RequestID, URL: c.Url, UserAgent: c.UserAgent, Release: c.Release})
	}
	return out, next, nil
}

// requireDebug checks the role and audits the read: logs hold customers' requests.
func (s *Service) requireDebug(ctx context.Context, actor uuid.UUID, action string) error {
	if err := s.requireAny(ctx, actor, debugReaders, action, uuid.Nil); err != nil {
		return err
	}
	return audit(ctx, staffstore.New(s.pool), actor, action, "success", uuid.Nil)
}

func text(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func int4(n int) pgtype.Int4 { return pgtype.Int4{Int32: int32(n), Valid: n != 0} }
