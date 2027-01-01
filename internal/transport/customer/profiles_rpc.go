package customer

import (
	"context"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

func profileInfoToProto(p tenancy.ProfileInfo) *customerv1.ProfileInfo {
	return &customerv1.ProfileInfo{Id: p.ID.String(), Time: timestamppb.New(p.At), Platform: p.Platform, AppVersion: p.AppVersion, AppBuild: p.AppBuild,
		TraceId: p.TraceID, Screen: p.Screen, DurationMs: int32(p.DurationMs)}
}

func (h monitoringRPC) SetProfileSampleRate(ctx context.Context, r *connect.Request[customerv1.SetProfileSampleRateRequest]) (*connect.Response[customerv1.SetProfileSampleRateResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.SetProfileSampleRateRequest) (*customerv1.SetProfileSampleRateResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		if err := h.orgs.SetProfileSampleRate(ctx, tenancy.IdentityActor(me), orgID, appID, float64(m.GetRate())); err != nil {
			return nil, err
		}
		return &customerv1.SetProfileSampleRateResponse{}, nil
	})
}

func (h monitoringRPC) GetProfiles(ctx context.Context, r *connect.Request[customerv1.GetProfilesRequest]) (*connect.Response[customerv1.GetProfilesResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetProfilesRequest) (*customerv1.GetProfilesResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		sum, err := h.orgs.GetProfiles(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetScreen(), int(m.GetDays()))
		if err != nil {
			return nil, err
		}
		out := &customerv1.GetProfilesData{TotalMs: int32(sum.TotalMs)}
		for _, p := range sum.Profiles {
			out.Profiles = append(out.Profiles, profileInfoToProto(p))
		}
		for _, f := range sum.Functions {
			out.Functions = append(out.Functions, &customerv1.FunctionTime{Function: f.Function, Module: f.Module, InApp: f.InApp, SelfMs: int32(f.SelfMs)})
		}
		return &customerv1.GetProfilesResponse{Data: out}, nil
	})
}

func (h monitoringRPC) GetPerformanceProfile(ctx context.Context, r *connect.Request[customerv1.GetPerformanceProfileRequest]) (*connect.Response[customerv1.GetPerformanceProfileResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetPerformanceProfileRequest) (*customerv1.GetPerformanceProfileResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		id, err := parseID(m.GetId())
		if err != nil {
			return nil, err
		}
		info, p, err := h.orgs.GetProfile(ctx, tenancy.IdentityActor(me), orgID, appID, id)
		if err != nil {
			return nil, err
		}
		out := &customerv1.GetPerformanceProfileData{Info: profileInfoToProto(info)}
		for _, f := range p.Frames {
			out.Frames = append(out.Frames, &customerv1.ProfileFrame{Function: f.Function, Module: f.Module, File: f.File, Line: f.Line, InApp: f.InApp})
		}
		for _, s := range p.Samples {
			stack := make([]int32, len(s.Stack))
			for i, v := range s.Stack {
				stack[i] = int32(v)
			}
			out.Samples = append(out.Samples, &customerv1.ProfileSample{T: int32(s.T), Stack: stack})
		}
		return &customerv1.GetPerformanceProfileResponse{Data: out}, nil
	})
}
