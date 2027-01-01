package customer

import (
	"context"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

func (h monitoringRPC) ListFeedback(ctx context.Context, r *connect.Request[customerv1.ListFeedbackRequest]) (*connect.Response[customerv1.ListFeedbackResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListFeedbackRequest) (*customerv1.ListFeedbackResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		list, err := h.orgs.ListFeedback(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetStatus(), m.GetIssueNumber(), m.GetIncludeContact())
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListFeedbackData{}
		for _, f := range list {
			fb := &customerv1.UserFeedback{Id: f.ID.String(), Time: timestamppb.New(f.At), Platform: f.Platform, AppVersion: f.AppVersion, AppBuild: f.AppBuild,
				Message: f.Message, Name: f.Name, Email: f.Email, Status: f.Status, IssueNumber: f.IssueNumber, IssueType: f.IssueType}
			if !f.ResolvedAt.IsZero() {
				fb.ResolveTime = timestamppb.New(f.ResolvedAt)
			}
			out.Feedback = append(out.Feedback, fb)
		}
		return &customerv1.ListFeedbackResponse{Data: out}, nil
	})
}

func (h monitoringRPC) SetFeedbackStatus(ctx context.Context, r *connect.Request[customerv1.SetFeedbackStatusRequest]) (*connect.Response[customerv1.SetFeedbackStatusResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.SetFeedbackStatusRequest) (*customerv1.SetFeedbackStatusResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		id, err := parseID(m.GetId())
		if err != nil {
			return nil, err
		}
		if err := h.orgs.SetFeedbackStatus(ctx, tenancy.IdentityActor(me), orgID, appID, id, m.GetStatus()); err != nil {
			return nil, err
		}
		return &customerv1.SetFeedbackStatusResponse{}, nil
	})
}
