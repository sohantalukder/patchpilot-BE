package admin

import (
	"context"
	"log/slog"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/sohantalukder/patchpilot/internal/domain/staffroles"
	adminv1 "github.com/sohantalukder/patchpilot/internal/gen/admin/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/admin/v1/adminv1connect"
)

// debugRPC implements admin.v1.Debug (ADR-0022).
type debugRPC struct {
	roles *staffroles.Service
	log   *slog.Logger
}

var _ adminv1connect.DebugHandler = debugRPC{}

func (h debugRPC) fail(ctx context.Context, err error) error { return staffRPC(h).rpcError(ctx, err) }

func (h debugRPC) SearchRequests(ctx context.Context, r *connect.Request[adminv1.SearchRequestsRequest]) (*connect.Response[adminv1.SearchRequestsResponse], error) {
	me, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	m := r.Msg
	f := staffroles.RequestFilter{RequestID: m.GetRequestId(), Service: m.GetService(), PathContains: m.GetPathContains(),
		MinStatus: int(m.GetMinStatus()), MaxStatus: int(m.GetMaxStatus()), BeforeID: m.GetBeforeId(), Limit: int(m.GetPageSize())}
	if m.GetOrganizationId() != "" {
		id, err := uuid.Parse(m.GetOrganizationId())
		if err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		f.OrgID = id
	}
	if m.GetSince() != nil {
		f.Since = m.GetSince().AsTime()
	}
	if m.GetUntil() != nil {
		f.Until = m.GetUntil().AsTime()
	}
	rows, err := h.roles.SearchRequests(ctx, me, f)
	if err != nil {
		return nil, h.fail(ctx, err)
	}
	out := &adminv1.SearchRequestsResponse{Data: &adminv1.SearchRequestsData{}}
	for _, x := range rows {
		out.Data.Requests = append(out.Data.Requests, summaryProto(x))
	}
	return connect.NewResponse(out), nil
}

func (h debugRPC) GetRequest(ctx context.Context, r *connect.Request[adminv1.GetRequestRequest]) (*connect.Response[adminv1.GetRequestResponse], error) {
	me, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	d, err := h.roles.Request(ctx, me, r.Msg.GetId())
	if err != nil {
		return nil, h.fail(ctx, err)
	}
	data := &adminv1.GetRequestData{Request: summaryProto(d.RequestSummary), Query: d.Query, UserAgent: d.UserAgent, RequestHeaders: d.Headers,
		RequestBody: d.RequestBody, ResponseBody: d.ResponseBody, RequestBytes: d.RequestBytes, ResponseBytes: d.ResponseBytes, Truncated: d.Truncated}
	if d.ActorID != uuid.Nil {
		data.ActorId = d.ActorID.String()
	}
	for _, l := range d.Logs {
		data.Logs = append(data.Logs, &adminv1.AppLog{OccurTime: timestamppb.New(l.At), Service: l.Service, Level: l.Level, Message: l.Message, Attrs: l.Attrs})
	}
	for _, c := range d.Crashes {
		data.Crashes = append(data.Crashes, crashProto(c))
	}
	return connect.NewResponse(&adminv1.GetRequestResponse{Data: data}), nil
}

func (h debugRPC) ListCrashGroups(ctx context.Context, r *connect.Request[adminv1.ListCrashGroupsRequest]) (*connect.Response[adminv1.ListCrashGroupsResponse], error) {
	me, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	days := int(r.Msg.GetDays())
	if days == 0 {
		days = 7
	}
	groups, next, err := h.roles.CrashGroups(ctx, me, days, pageOf(r.Msg))
	if err != nil {
		return nil, h.fail(ctx, err)
	}
	out := &adminv1.ListCrashGroupsResponse{Data: &adminv1.ListCrashGroupsData{NextPageToken: next}}
	for _, g := range groups {
		out.Data.Groups = append(out.Data.Groups, &adminv1.CrashGroup{Fingerprint: g.Fingerprint, Occurrences: g.Occurrences, FirstSeen: timestamppb.New(g.FirstSeen),
			LastSeen: timestamppb.New(g.LastSeen), Source: g.Source, Service: g.Service, Message: g.Message})
	}
	return connect.NewResponse(out), nil
}

func (h debugRPC) ListCrashes(ctx context.Context, r *connect.Request[adminv1.ListCrashesRequest]) (*connect.Response[adminv1.ListCrashesResponse], error) {
	me, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	crashes, next, err := h.roles.Crashes(ctx, me, r.Msg.GetFingerprint(), pageOf(r.Msg))
	if err != nil {
		return nil, h.fail(ctx, err)
	}
	out := &adminv1.ListCrashesResponse{Data: &adminv1.ListCrashesData{NextPageToken: next}}
	for _, c := range crashes {
		out.Data.Crashes = append(out.Data.Crashes, crashProto(c))
	}
	return connect.NewResponse(out), nil
}

func summaryProto(x staffroles.RequestSummary) *adminv1.RequestSummary {
	p := &adminv1.RequestSummary{Id: x.ID, OccurTime: timestamppb.New(x.At), Service: x.Service, RequestId: x.RequestID, Method: x.Method, Path: x.Path,
		Status: int32(x.Status), DurationMs: int32(x.DurationMS), ActorType: x.ActorType}
	if x.OrgID != uuid.Nil {
		p.OrganizationId = x.OrgID.String()
	}
	return p
}

func crashProto(c staffroles.CrashRecord) *adminv1.Crash {
	return &adminv1.Crash{Id: c.ID, OccurTime: timestamppb.New(c.At), Source: c.Source, Service: c.Service, Message: c.Message, Stack: c.Stack,
		Fingerprint: c.Fingerprint, RequestId: c.RequestID, Url: c.URL, UserAgent: c.UserAgent, Release: c.Release}
}
