package admin

import (
	"context"
	"log/slog"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/sohantalukder/patchpilot/internal/domain/staffroles"
	adminv1 "github.com/sohantalukder/patchpilot/internal/gen/admin/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/admin/v1/adminv1connect"
)

// supportRPC implements admin.v1.Support (ADR-0020).
type supportRPC struct {
	roles *staffroles.Service
	log   *slog.Logger
}

var _ adminv1connect.SupportHandler = supportRPC{}

func (h supportRPC) fail(ctx context.Context, err error) error { return staffRPC(h).rpcError(ctx, err) }

func (h supportRPC) RequestAccess(ctx context.Context, r *connect.Request[adminv1.RequestAccessRequest]) (*connect.Response[adminv1.RequestAccessResponse], error) {
	me, org, err := callerAndTarget(ctx, r.Msg.GetOrganizationId())
	if err != nil {
		return nil, err
	}
	g, err := h.roles.RequestAccess(ctx, me.ID, org, r.Msg.GetPurpose())
	if err != nil {
		return nil, h.fail(ctx, err)
	}
	return connect.NewResponse(&adminv1.RequestAccessResponse{Data: &adminv1.RequestAccessData{Grant: grantProto(g)}}), nil
}

func (h supportRPC) ListMyGrants(ctx context.Context, r *connect.Request[adminv1.ListMyGrantsRequest]) (*connect.Response[adminv1.ListMyGrantsResponse], error) {
	me, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	grants, next, err := h.roles.MyGrants(ctx, me, pageOf(r.Msg))
	if err != nil {
		return nil, h.fail(ctx, err)
	}
	out := &adminv1.ListMyGrantsResponse{Data: &adminv1.ListMyGrantsData{NextPageToken: next}}
	for _, g := range grants {
		out.Data.Grants = append(out.Data.Grants, grantProto(g))
	}
	return connect.NewResponse(out), nil
}

func (h supportRPC) GetSupportView(ctx context.Context, r *connect.Request[adminv1.GetSupportViewRequest]) (*connect.Response[adminv1.GetSupportViewResponse], error) {
	me, org, err := callerAndTarget(ctx, r.Msg.GetOrganizationId())
	if err != nil {
		return nil, err
	}
	v, err := h.roles.View(ctx, me.ID, org)
	if err != nil {
		return nil, h.fail(ctx, err)
	}
	d := &adminv1.GetSupportViewData{OrganizationName: v.OrgName, ExpireTime: optionalTime(v.ExpiresAt)}
	for _, a := range v.Apps {
		app := &adminv1.SupportApp{Id: a.ID.String(), Name: a.Name, Framework: a.Framework}
		for _, c := range a.Channels {
			app.Channels = append(app.Channels, &adminv1.SupportChannel{Id: c.ID.String(), Name: c.Name, ApprovalRequired: c.ApprovalRequired})
		}
		d.Apps = append(d.Apps, app)
	}
	for _, x := range v.Deployments {
		d.Deployments = append(d.Deployments, &adminv1.SupportDeployment{Id: x.ID.String(), AppId: x.AppID.String(), ChannelId: x.ChannelID.String(),
			Platform: x.Platform, UpdateNumber: x.UpdateNumber, RevisionNumber: x.RevisionNumber, State: x.State, MaxBasisPoints: x.MaxBasisPoints, CreateTime: timestamppb.New(x.CreatedAt)})
	}
	for _, e := range v.Audit {
		d.AuditEvents = append(d.AuditEvents, &adminv1.SupportAuditEvent{OccurTime: timestamppb.New(e.OccurredAt), Action: e.Action, Outcome: e.Outcome, ActorType: e.ActorType})
	}
	return connect.NewResponse(&adminv1.GetSupportViewResponse{Data: d}), nil
}

func grantProto(g staffroles.Grant) *adminv1.SupportGrant {
	return &adminv1.SupportGrant{Id: g.ID.String(), OrganizationId: g.OrgID.String(), OrganizationName: g.OrgName, Purpose: g.Purpose,
		Status: g.Status, RequestTime: timestamppb.New(g.RequestedAt), ExpireTime: optionalTime(g.ExpiresAt)}
}

func optionalTime(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}
