package customer

import (
	"context"
	"log/slog"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/sohantalukder/patchpilot/internal/domain/billing"
	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// billingRPC serves Billing (ADR-0019).
type billingRPC struct {
	orgs *tenancy.Service
	log  *slog.Logger
}

func (h billingRPC) rpc() organizationRPC { return organizationRPC(h) }

func (h billingRPC) ListPlans(ctx context.Context, r *connect.Request[customerv1.ListPlansRequest]) (*connect.Response[customerv1.ListPlansResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.ListPlansRequest) (*customerv1.ListPlansResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		plans, err := h.orgs.ListPlans(ctx, me, orgID)
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListPlansResponse{Data: &customerv1.ListPlansData{}}
		for _, p := range plans {
			out.Data.Plans = append(out.Data.Plans, planProto(p))
		}
		return out, nil
	})
}

func (h billingRPC) GetUsage(ctx context.Context, r *connect.Request[customerv1.GetUsageRequest]) (*connect.Response[customerv1.GetUsageResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.GetUsageRequest) (*customerv1.GetUsageResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		u, err := h.orgs.GetUsage(ctx, me, orgID)
		if err != nil {
			return nil, err
		}
		d := &customerv1.GetUsageData{
			Plan: planProto(u.Plan), Month: u.Quota.Month.Format("2006-01"), ActivationsUsed: u.Quota.Used,
			OverLimitTime: optTimestamp(u.Quota.OverSince), RestrictTime: optTimestamp(u.Quota.RestrictedAt()),
			AppsUsed: int32(u.Apps), SeatsUsed: int32(u.Seats), ResetTime: optTimestamp(u.ResetsAt),
		}
		for _, a := range u.ByDay {
			d.ByDay = append(d.ByDay, &customerv1.DailyActivations{Day: day(a.Day), Activations: a.Activations})
		}
		for _, a := range u.ByApp {
			d.ByApp = append(d.ByApp, &customerv1.AppActivations{AppId: a.AppID.String(), Activations: a.Activations})
		}
		return &customerv1.GetUsageResponse{Data: d}, nil
	})
}

func (h billingRPC) GetBilling(ctx context.Context, r *connect.Request[customerv1.GetBillingRequest]) (*connect.Response[customerv1.GetBillingResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.GetBillingRequest) (*customerv1.GetBillingResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		b, err := h.orgs.GetBilling(ctx, me, orgID)
		if err != nil {
			return nil, err
		}
		d := &customerv1.GetBillingData{
			Plan: planProto(b.Plan), Month: b.Quota.Month.Format("2006-01"), ActivationsUsed: b.Quota.Used,
			OverLimitTime: optTimestamp(b.Quota.OverSince), RestrictTime: optTimestamp(b.Quota.RestrictedAt()),
			AppsUsed: int32(b.Apps), SeatsUsed: int32(b.Seats), CheckoutAvailable: b.CheckoutAvailable,
		}
		if s := b.Subscription; s != nil {
			d.Subscription = &customerv1.Subscription{Plan: planProto(s.Plan), Status: s.Status, PeriodStart: optTimestamp(s.PeriodStart),
				PeriodEnd: optTimestamp(s.PeriodEnd), CancelTime: optTimestamp(s.CancelAt)}
			if s.Status == billing.StatusPastDue {
				d.Subscription.GraceEnd = timestamppb.New(s.PastDueSince.Add(billing.PaymentGrace))
			}
		}
		for _, u := range b.History {
			d.History = append(d.History, &customerv1.Usage{Month: u.Month.Format("2006-01"), Activations: u.Activations})
		}
		for _, i := range b.Invoices {
			d.Invoices = append(d.Invoices, &customerv1.Invoice{Id: i.ID, Status: i.Status, Number: i.Number, Currency: i.Currency,
				TotalMinor: i.TotalMinor, BillTime: optTimestamp(i.BilledAt)})
		}
		return &customerv1.GetBillingResponse{Data: d}, nil
	})
}

func (h billingRPC) StartCheckout(ctx context.Context, r *connect.Request[customerv1.StartCheckoutRequest]) (*connect.Response[customerv1.StartCheckoutResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.StartCheckoutRequest) (*customerv1.StartCheckoutResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		url, err := h.orgs.StartCheckout(ctx, me, orgID, m.GetPlanCode())
		if err != nil {
			return nil, err
		}
		return &customerv1.StartCheckoutResponse{Data: &customerv1.StartCheckoutData{CheckoutUrl: url}}, nil
	})
}

func (h billingRPC) ChangePlan(ctx context.Context, r *connect.Request[customerv1.ChangePlanRequest]) (*connect.Response[customerv1.ChangePlanResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.ChangePlanRequest) (*customerv1.ChangePlanResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		if err := h.orgs.ChangePlan(ctx, me, orgID, m.GetPlanCode()); err != nil {
			return nil, err
		}
		return &customerv1.ChangePlanResponse{Data: &customerv1.ChangePlanData{}}, nil
	})
}

func (h billingRPC) OpenBillingPortal(ctx context.Context, r *connect.Request[customerv1.OpenBillingPortalRequest]) (*connect.Response[customerv1.OpenBillingPortalResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.OpenBillingPortalRequest) (*customerv1.OpenBillingPortalResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		url, err := h.orgs.BillingPortal(ctx, me, orgID)
		if err != nil {
			return nil, err
		}
		return &customerv1.OpenBillingPortalResponse{Data: &customerv1.OpenBillingPortalData{PortalUrl: url}}, nil
	})
}

func (h billingRPC) GetInvoiceLink(ctx context.Context, r *connect.Request[customerv1.GetInvoiceLinkRequest]) (*connect.Response[customerv1.GetInvoiceLinkResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.GetInvoiceLinkRequest) (*customerv1.GetInvoiceLinkResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		url, err := h.orgs.InvoiceURL(ctx, me, orgID, m.GetInvoiceId())
		if err != nil {
			return nil, err
		}
		return &customerv1.GetInvoiceLinkResponse{Data: &customerv1.GetInvoiceLinkData{InvoiceUrl: url}}, nil
	})
}

func planProto(p billing.Plan) *customerv1.Plan {
	return &customerv1.Plan{Code: p.Code, Version: int32(p.Version), Name: p.Name, PriceCents: int32(p.PriceCents), MaxApps: int32(p.MaxApps),
		MonthlyActivations: int32(p.MonthlyActivations), Seats: int32(p.Seats), RetentionDays: int32(p.RetentionDays),
		Purchasable: p.PriceCents > 0 && p.ProviderPriceID != ""}
}
