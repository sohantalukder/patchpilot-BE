package admin

import (
	"context"
	"log/slog"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/sohantalukder/patchpilot/internal/domain/billing"
	"github.com/sohantalukder/patchpilot/internal/domain/staffroles"
	adminv1 "github.com/sohantalukder/patchpilot/internal/gen/admin/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/admin/v1/adminv1connect"
)

// financeRPC implements admin.v1.Finance (ADR-0019 §7).
type financeRPC struct {
	roles *staffroles.Service
	log   *slog.Logger
}

var _ adminv1connect.FinanceHandler = financeRPC{}

func (h financeRPC) fail(ctx context.Context, err error) error { return staffRPC(h).rpcError(ctx, err) }

func (h financeRPC) ListPlans(ctx context.Context, _ *connect.Request[adminv1.ListPlansRequest]) (*connect.Response[adminv1.ListPlansResponse], error) {
	me, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	plans, err := h.roles.ListPlans(ctx, me)
	if err != nil {
		return nil, h.fail(ctx, err)
	}
	out := &adminv1.ListPlansResponse{Data: &adminv1.ListPlansData{}}
	for _, p := range plans {
		out.Data.Plans = append(out.Data.Plans, planVersionProto(p))
	}
	return connect.NewResponse(out), nil
}

func (h financeRPC) ProposePlan(ctx context.Context, r *connect.Request[adminv1.ProposePlanRequest]) (*connect.Response[adminv1.ProposePlanResponse], error) {
	me, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	m := r.Msg
	p, err := h.roles.ProposePlan(ctx, me, staffroles.NewPlan{
		Code: m.GetCode(), Name: m.GetName(), ProviderPriceID: m.GetProviderPriceId(), PriceCents: int(m.GetPriceCents()), MaxApps: int(m.GetMaxApps()),
		MonthlyActivations: int(m.GetMonthlyActivations()), Seats: int(m.GetSeats()), RetentionDays: int(m.GetRetentionDays()),
	})
	if err != nil {
		return nil, h.fail(ctx, err)
	}
	return connect.NewResponse(&adminv1.ProposePlanResponse{Data: &adminv1.ProposePlanData{Plan: planVersionProto(p)}}), nil
}

func (h financeRPC) ApprovePlan(ctx context.Context, r *connect.Request[adminv1.ApprovePlanRequest]) (*connect.Response[adminv1.ApprovePlanResponse], error) {
	me, id, err := callerAndTarget(ctx, r.Msg.GetPlanId())
	if err != nil {
		return nil, err
	}
	if err := h.roles.ApprovePlan(ctx, me.ID, me.AuthTime, id); err != nil {
		return nil, h.fail(ctx, err)
	}
	return connect.NewResponse(&adminv1.ApprovePlanResponse{Data: &adminv1.ApprovePlanData{}}), nil
}

func (h financeRPC) SetPlanPrice(ctx context.Context, r *connect.Request[adminv1.SetPlanPriceRequest]) (*connect.Response[adminv1.SetPlanPriceResponse], error) {
	me, id, err := callerAndTarget(ctx, r.Msg.GetPlanId())
	if err != nil {
		return nil, err
	}
	if err := h.roles.SetPlanPrice(ctx, me.ID, id, r.Msg.GetProviderPriceId()); err != nil {
		return nil, h.fail(ctx, err)
	}
	return connect.NewResponse(&adminv1.SetPlanPriceResponse{Data: &adminv1.SetPlanPriceData{}}), nil
}

func (h financeRPC) GetFinanceOverview(ctx context.Context, _ *connect.Request[adminv1.GetFinanceOverviewRequest]) (*connect.Response[adminv1.GetFinanceOverviewResponse], error) {
	me, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	f, err := h.roles.FinanceOverview(ctx, me)
	if err != nil {
		return nil, h.fail(ctx, err)
	}
	d := &adminv1.GetFinanceOverviewData{ListPriceMrrCents: f.ListPriceMRRCents, FailedEvents: int32(f.FailedEvents)}
	for _, s := range f.Subscriptions {
		d.Subscriptions = append(d.Subscriptions, &adminv1.SubscriptionState{OrganizationId: s.OrgID.String(), PlanCode: s.PlanCode,
			PlanVersion: int32(s.PlanVersion), PriceCents: int32(s.PriceCents), Status: s.Status, PeriodEnd: optTime(s.PeriodEnd),
			PastDueTime: optTime(s.PastDueSince), CancelTime: optTime(s.CancelAt), UpdateTime: optTime(s.UpdatedAt)})
	}
	for _, a := range f.Adjustments {
		d.Adjustments = append(d.Adjustments, &adminv1.Adjustment{OrganizationId: a.OrgID.String(), Id: a.ID, TransactionId: a.TransactionID,
			Action: a.Action, Status: a.Status, Currency: a.Currency, TotalMinor: a.TotalMinor, UpdateTime: optTime(a.UpdatedAt)})
	}
	return connect.NewResponse(&adminv1.GetFinanceOverviewResponse{Data: d}), nil
}

func (h financeRPC) ListBillingEvents(ctx context.Context, r *connect.Request[adminv1.ListBillingEventsRequest]) (*connect.Response[adminv1.ListBillingEventsResponse], error) {
	me, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	evs, next, err := h.roles.ListBillingEvents(ctx, me, r.Msg.GetStatus(), pageOf(r.Msg))
	if err != nil {
		return nil, h.fail(ctx, err)
	}
	out := &adminv1.ListBillingEventsResponse{Data: &adminv1.ListBillingEventsData{NextPageToken: next}}
	for _, e := range evs {
		out.Data.Events = append(out.Data.Events, &adminv1.BillingEvent{Id: e.ID, Type: e.Type, Status: e.Status, Error: e.Error, Attempts: int32(e.Attempts),
			OccurTime: optTime(e.OccurredAt), ReceiveTime: optTime(e.ReceivedAt), ProcessTime: optTime(e.ProcessedAt)})
	}
	return connect.NewResponse(out), nil
}

func (h financeRPC) RetryBillingEvent(ctx context.Context, r *connect.Request[adminv1.RetryBillingEventRequest]) (*connect.Response[adminv1.RetryBillingEventResponse], error) {
	me, err := callerID(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.roles.RetryBillingEvent(ctx, me, r.Msg.GetEventId()); err != nil {
		return nil, h.fail(ctx, err)
	}
	return connect.NewResponse(&adminv1.RetryBillingEventResponse{Data: &adminv1.RetryBillingEventData{}}), nil
}

func planVersionProto(p billing.Plan) *adminv1.PlanVersion {
	out := &adminv1.PlanVersion{Id: p.ID.String(), Code: p.Code, Version: int32(p.Version), Name: p.Name, PriceCents: int32(p.PriceCents),
		MaxApps: int32(p.MaxApps), MonthlyActivations: int32(p.MonthlyActivations), Seats: int32(p.Seats), RetentionDays: int32(p.RetentionDays),
		ProviderPriceId: p.ProviderPriceID, Published: p.Published, PublishTime: optTime(p.PublishedAt)}
	if p.ProposedBy != uuid.Nil {
		out.ProposedBy = p.ProposedBy.String()
	}
	if p.ApprovedBy != uuid.Nil {
		out.ApprovedBy = p.ApprovedBy.String()
	}
	return out
}

func optTime(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}
