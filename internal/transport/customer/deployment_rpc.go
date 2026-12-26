package customer

import (
	"context"
	"log/slog"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/signing"
	"github.com/sohantalukder/patchpilot/internal/transport/websession"
)

// deploymentRPC serves DeploymentService for signed-in members (ADR-0015).
type deploymentRPC struct {
	orgs *tenancy.Service
	log  *slog.Logger
}

func (h deploymentRPC) rpc() organizationRPC { return organizationRPC(h) }

func (h deploymentRPC) ListDeployments(ctx context.Context, r *connect.Request[customerv1.ListDeploymentsRequest]) (*connect.Response[customerv1.ListDeploymentsResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.ListDeploymentsRequest) (*customerv1.ListDeploymentsResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		list, next, err := h.orgs.ListDeployments(ctx, tenancy.IdentityActor(me), orgID, appID, pageOf(m))
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListDeploymentsResponse{Data: &customerv1.ListDeploymentsData{NextPageToken: next}}
		for _, d := range list {
			out.Data.Deployments = append(out.Data.Deployments, deploymentProto(d, me))
		}
		return out, nil
	})
}

func (h deploymentRPC) GetDeployment(ctx context.Context, r *connect.Request[customerv1.GetDeploymentRequest]) (*connect.Response[customerv1.GetDeploymentResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.GetDeploymentRequest) (*customerv1.GetDeploymentResponse, error) {
		orgID, appID, id, err := deploymentIDs(m.GetOrganizationId(), m.GetAppId(), m.GetDeploymentId())
		if err != nil {
			return nil, err
		}
		d, err := h.orgs.GetDeployment(ctx, tenancy.IdentityActor(me), orgID, appID, id)
		if err != nil {
			return nil, err
		}
		out := &customerv1.GetDeploymentResponse{Data: &customerv1.GetDeploymentData{Deployment: deploymentProto(d, me), ApprovalRequest: string(d.ApprovalRequest)}}
		for _, st := range d.Steps {
			out.Data.Steps = append(out.Data.Steps, stepProto(st))
		}
		return out, nil
	})
}

func (h deploymentRPC) CreateDeployment(ctx context.Context, r *connect.Request[customerv1.CreateDeploymentRequest]) (*connect.Response[customerv1.CreateDeploymentResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.CreateDeploymentRequest) (*customerv1.CreateDeploymentResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		in := tenancy.NewDeployment{RevisionNumber: int(m.GetRevisionNumber()), Channel: m.GetChannel(), MaxBasisPoints: int(m.GetMaxBasisPoints())}
		if m.GetUpdateId() != "" || in.RevisionNumber == 0 {
			if in.UpdateID, err = parseID(m.GetUpdateId()); err != nil {
				return nil, err
			}
		}
		d, err := h.orgs.CreateDeployment(ctx, tenancy.IdentityActor(me), orgID, appID, in)
		if err != nil {
			return nil, err
		}
		return &customerv1.CreateDeploymentResponse{Data: &customerv1.CreateDeploymentData{Deployment: deploymentProto(d, me)}}, nil
	})
}

func (h deploymentRPC) DecideDeployment(ctx context.Context, r *connect.Request[customerv1.DecideDeploymentRequest]) (*connect.Response[customerv1.DecideDeploymentResponse], error) {
	caller, err := websession.CallerFrom(ctx)
	if err != nil {
		return nil, err
	}
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.DecideDeploymentRequest) (*customerv1.DecideDeploymentResponse, error) {
		orgID, appID, id, err := deploymentIDs(m.GetOrganizationId(), m.GetAppId(), m.GetDeploymentId())
		if err != nil {
			return nil, err
		}
		d, err := h.orgs.DecideDeployment(ctx, me, caller.Identity.AuthTime, orgID, appID, id, m.GetApprovalDigest(), m.GetApprove())
		if err != nil {
			return nil, err
		}
		return &customerv1.DecideDeploymentResponse{Data: &customerv1.DecideDeploymentData{Deployment: deploymentProto(d, me)}}, nil
	})
}

func (h deploymentRPC) PrepareStep(ctx context.Context, r *connect.Request[customerv1.PrepareStepRequest]) (*connect.Response[customerv1.PrepareStepResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.PrepareStepRequest) (*customerv1.PrepareStepResponse, error) {
		orgID, appID, id, err := deploymentIDs(m.GetOrganizationId(), m.GetAppId(), m.GetDeploymentId())
		if err != nil {
			return nil, err
		}
		action := signing.ActionActivate
		if m.GetWithdraw() {
			action = signing.ActionWithdraw
		}
		st, err := h.orgs.PrepareStep(ctx, tenancy.IdentityActor(me), orgID, appID, id, action, int(m.GetBasisPoints()))
		if err != nil {
			return nil, err
		}
		return &customerv1.PrepareStepResponse{Data: &customerv1.PrepareStepData{Step: stepProto(st)}}, nil
	})
}

func (h deploymentRPC) PauseDeployment(ctx context.Context, r *connect.Request[customerv1.PauseDeploymentRequest]) (*connect.Response[customerv1.PauseDeploymentResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.PauseDeploymentRequest) (*customerv1.PauseDeploymentResponse, error) {
		orgID, appID, id, err := deploymentIDs(m.GetOrganizationId(), m.GetAppId(), m.GetDeploymentId())
		if err != nil {
			return nil, err
		}
		d, err := h.orgs.PauseDeployment(ctx, tenancy.IdentityActor(me), orgID, appID, id)
		if err != nil {
			return nil, err
		}
		return &customerv1.PauseDeploymentResponse{Data: &customerv1.PauseDeploymentData{Deployment: deploymentProto(d, me)}}, nil
	})
}

func (h deploymentRPC) ResumeDeployment(ctx context.Context, r *connect.Request[customerv1.ResumeDeploymentRequest]) (*connect.Response[customerv1.ResumeDeploymentResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.ResumeDeploymentRequest) (*customerv1.ResumeDeploymentResponse, error) {
		orgID, appID, id, err := deploymentIDs(m.GetOrganizationId(), m.GetAppId(), m.GetDeploymentId())
		if err != nil {
			return nil, err
		}
		d, err := h.orgs.ResumeDeployment(ctx, tenancy.IdentityActor(me), orgID, appID, id)
		if err != nil {
			return nil, err
		}
		return &customerv1.ResumeDeploymentResponse{Data: &customerv1.ResumeDeploymentData{Deployment: deploymentProto(d, me)}}, nil
	})
}

func (h deploymentRPC) SetDeploymentGuardrail(ctx context.Context, r *connect.Request[customerv1.SetDeploymentGuardrailRequest]) (*connect.Response[customerv1.SetDeploymentGuardrailResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.SetDeploymentGuardrailRequest) (*customerv1.SetDeploymentGuardrailResponse, error) {
		orgID, appID, id, err := deploymentIDs(m.GetOrganizationId(), m.GetAppId(), m.GetDeploymentId())
		if err != nil {
			return nil, err
		}
		g := tenancy.Guardrail{MaxRollbackBP: int(m.GetGuardrail().GetMaxRollbackBasisPoints()), MinStarts: int(m.GetGuardrail().GetMinStarts())}
		d, err := h.orgs.SetDeploymentGuardrail(ctx, tenancy.IdentityActor(me), orgID, appID, id, g)
		if err != nil {
			return nil, err
		}
		return &customerv1.SetDeploymentGuardrailResponse{Data: &customerv1.SetDeploymentGuardrailData{Deployment: deploymentProto(d, me)}}, nil
	})
}

func deploymentIDs(org, app, dep string) (uuid.UUID, uuid.UUID, uuid.UUID, error) {
	orgID, appID, err := orgAndApp(org, app)
	if err != nil {
		return uuid.Nil, uuid.Nil, uuid.Nil, err
	}
	id, err := parseID(dep)
	return orgID, appID, id, err
}

var deploymentStates = map[string]customerv1.DeploymentState{
	"awaiting_approval": customerv1.DeploymentState_DEPLOYMENT_STATE_AWAITING_APPROVAL,
	"approved":          customerv1.DeploymentState_DEPLOYMENT_STATE_APPROVED,
	"rejected":          customerv1.DeploymentState_DEPLOYMENT_STATE_REJECTED,
	"active":            customerv1.DeploymentState_DEPLOYMENT_STATE_ACTIVE,
	"paused":            customerv1.DeploymentState_DEPLOYMENT_STATE_PAUSED,
	"superseded":        customerv1.DeploymentState_DEPLOYMENT_STATE_SUPERSEDED,
	"withdrawn":         customerv1.DeploymentState_DEPLOYMENT_STATE_WITHDRAWN,
}

func deploymentProto(d tenancy.Deployment, me uuid.UUID) *customerv1.Deployment {
	out := &customerv1.Deployment{
		Id: d.ID.String(), Track: customerv1.DeploymentTrack_DEPLOYMENT_TRACK_CODE, Platform: platformProto(d.Platform), Channel: d.Channel,
		State: deploymentStates[d.State], MaxBasisPoints: int32(d.MaxBasisPoints), CurrentBasisPoints: int32(d.CurrentBasisPoints),
		LatestGeneration: d.LatestGeneration, ApprovalRequired: d.ApprovalRequired, ApprovalDigest: d.ApprovalDigest,
		RequestedByToken: d.RequestedBy == "api_token", RequestedByMe: d.RequestedByIdentity == me, CreateTime: timestamppb.New(d.CreatedAt),
	}
	if d.Track == "data" {
		out.Track, out.RevisionNumber = customerv1.DeploymentTrack_DEPLOYMENT_TRACK_DATA, int32(d.RevisionNumber)
		out.Schema = &customerv1.DataSchemaRef{Name: d.Schema.Name, Major: int32(d.Schema.Major)}
	} else {
		out.RuntimeId, out.UpdateId, out.UpdateNumber = d.RuntimeID.String(), d.UpdateID.String(), int32(d.UpdateNumber)
	}
	if d.DecidedAt != nil {
		out.DecideTime = timestamppb.New(*d.DecidedAt)
	}
	if d.ApprovalExpiresAt != nil {
		out.ApprovalExpireTime = timestamppb.New(*d.ApprovalExpiresAt)
	}
	if d.Guardrail.MinStarts > 0 {
		out.Guardrail = &customerv1.Guardrail{MaxRollbackBasisPoints: int32(d.Guardrail.MaxRollbackBP), MinStarts: int32(d.Guardrail.MinStarts)}
	}
	if d.Hold != nil {
		out.Hold = &customerv1.DeploymentHold{StaffName: d.Hold.StaffName, Reason: d.Hold.Reason, HoldTime: timestamppb.New(d.Hold.HeldAt)}
	}
	return out
}

func stepProto(st tenancy.Step) *customerv1.DeploymentStep {
	out := &customerv1.DeploymentStep{Id: st.ID.String(), Generation: st.Generation, Action: st.Action, BasisPoints: int32(st.BasisPoints),
		Published: st.Status == "published", ExpireTime: timestamppb.New(st.ExpiresAt), SignerKeyIds: st.SignerKeyIDs}
	if st.PublishedAt != nil {
		out.PublishTime = timestamppb.New(*st.PublishedAt)
	}
	return out
}
