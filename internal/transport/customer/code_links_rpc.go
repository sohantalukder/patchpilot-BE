package customer

import (
	"context"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

func codeSettingsToProto(c tenancy.CodeSettings) *customerv1.CodeSettingsData {
	out := &customerv1.CodeSettingsData{CodeMappings: c.CodeMappings, OwnershipRules: c.OwnershipRules, Trackers: c.Trackers, AutoAssign: c.AutoAssign}
	for _, m := range c.Mappings {
		out.Mappings = append(out.Mappings, &customerv1.CodeMapping{Prefix: m.Prefix, Repository: m.Repo, Branch: m.Branch, Path: m.Path})
	}
	for _, t := range c.TrackerList {
		out.TrackerList = append(out.TrackerList, &customerv1.Tracker{Kind: t.Kind, Url: t.URL, ProjectId: t.ProjectID, IssueTypeId: t.IssueTypeID})
	}
	return out
}

func commitToProto(c monitor.Commit) *customerv1.Commit {
	return &customerv1.Commit{Sha: c.SHA, Author: c.Author, Time: timestamppb.New(c.Time), Subject: c.Subject, Files: c.Files}
}

func linkToProto(l tenancy.IssueLink) *customerv1.IssueLink {
	return &customerv1.IssueLink{Id: l.ID.String(), Url: l.URL, CreatedBy: l.CreatedBy.String(), CreatedByName: l.CreatedByName, CreateTime: timestamppb.New(l.CreatedAt)}
}

func (h monitoringRPC) GetCodeSettings(ctx context.Context, r *connect.Request[customerv1.GetCodeSettingsRequest]) (*connect.Response[customerv1.GetCodeSettingsResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetCodeSettingsRequest) (*customerv1.GetCodeSettingsResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		c, err := h.orgs.GetCodeSettings(ctx, tenancy.IdentityActor(me), orgID, appID)
		if err != nil {
			return nil, err
		}
		return &customerv1.GetCodeSettingsResponse{Data: codeSettingsToProto(c)}, nil
	})
}

func (h monitoringRPC) SetCodeSettings(ctx context.Context, r *connect.Request[customerv1.SetCodeSettingsRequest]) (*connect.Response[customerv1.SetCodeSettingsResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.SetCodeSettingsRequest) (*customerv1.SetCodeSettingsResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		actor := tenancy.IdentityActor(me)
		if err := h.orgs.SetCodeSettings(ctx, actor, orgID, appID, tenancy.CodeSettings{CodeMappings: m.GetCodeMappings(),
			OwnershipRules: m.GetOwnershipRules(), Trackers: m.GetTrackers(), AutoAssign: m.GetAutoAssign()}); err != nil {
			return nil, err
		}
		c, err := h.orgs.GetCodeSettings(ctx, actor, orgID, appID)
		if err != nil {
			return nil, err
		}
		return &customerv1.SetCodeSettingsResponse{Data: codeSettingsToProto(c)}, nil
	})
}

func (h monitoringRPC) GetReleaseCommits(ctx context.Context, r *connect.Request[customerv1.GetReleaseCommitsRequest]) (*connect.Response[customerv1.GetReleaseCommitsResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetReleaseCommitsRequest) (*customerv1.GetReleaseCommitsResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		rc, err := h.orgs.GetReleaseCommits(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetPlatform(), m.GetAppVersion(), m.GetAppBuild())
		if err != nil {
			return nil, err
		}
		out := &customerv1.GetReleaseCommitsData{UpdateTime: timestamppb.New(rc.UpdatedAt), Platform: rc.Platform, AppBuild: rc.AppBuild}
		for _, c := range rc.Commits {
			out.Commits = append(out.Commits, commitToProto(c))
		}
		return &customerv1.GetReleaseCommitsResponse{Data: out}, nil
	})
}

func (h monitoringRPC) GetIssueCode(ctx context.Context, r *connect.Request[customerv1.GetIssueCodeRequest]) (*connect.Response[customerv1.GetIssueCodeResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetIssueCodeRequest) (*customerv1.GetIssueCodeResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		c, err := h.orgs.GetIssueCode(ctx, tenancy.IdentityActor(me), orgID, appID, tenancy.CodeQuery{Number: m.GetNumber(), Platform: m.GetPlatform(),
			AppVersion: m.GetAppVersion(), AppBuild: m.GetAppBuild(), Files: m.GetFiles(), Type: m.GetType()})
		if err != nil {
			return nil, err
		}
		out := &customerv1.GetIssueCodeData{HasCommits: c.HasCommits, OwnerName: c.OwnerName, OwnerRule: c.OwnerRule}
		if c.OwnerID != uuid.Nil {
			out.OwnerId = c.OwnerID.String()
		}
		for _, s := range c.Suspects {
			out.Suspects = append(out.Suspects, &customerv1.SuspectCommit{Commit: commitToProto(s.Commit), Frame: int32(s.Frame), File: s.File})
		}
		for _, l := range c.Links {
			out.Links = append(out.Links, linkToProto(l))
		}
		return &customerv1.GetIssueCodeResponse{Data: out}, nil
	})
}

func (h monitoringRPC) AddIssueLink(ctx context.Context, r *connect.Request[customerv1.AddIssueLinkRequest]) (*connect.Response[customerv1.AddIssueLinkResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.AddIssueLinkRequest) (*customerv1.AddIssueLinkResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		l, err := h.orgs.AddIssueLink(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetNumber(), m.GetUrl())
		if err != nil {
			return nil, err
		}
		return &customerv1.AddIssueLinkResponse{Data: linkToProto(l)}, nil
	})
}

func (h monitoringRPC) RemoveIssueLink(ctx context.Context, r *connect.Request[customerv1.RemoveIssueLinkRequest]) (*connect.Response[customerv1.RemoveIssueLinkResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.RemoveIssueLinkRequest) (*customerv1.RemoveIssueLinkResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		id, err := parseID(m.GetId())
		if err != nil {
			return nil, err
		}
		if err := h.orgs.RemoveIssueLink(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetNumber(), id); err != nil {
			return nil, err
		}
		return &customerv1.RemoveIssueLinkResponse{}, nil
	})
}

// idOrEmpty is "" for uuid.Nil, which stands for no actor.
func idOrEmpty(id uuid.UUID) string {
	if id == uuid.Nil {
		return ""
	}
	return id.String()
}

func (h monitoringRPC) ListMetricNames(ctx context.Context, r *connect.Request[customerv1.ListMetricNamesRequest]) (*connect.Response[customerv1.ListMetricNamesResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListMetricNamesRequest) (*customerv1.ListMetricNamesResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		names, err := h.orgs.ListMetricNames(ctx, tenancy.IdentityActor(me), orgID, appID)
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListMetricNamesData{}
		for _, n := range names {
			out.Metrics = append(out.Metrics, &customerv1.MetricName{Name: n.Name, Type: n.Type, Unit: n.Unit, LastSeenTime: timestamppb.New(n.LastSeen)})
		}
		return &customerv1.ListMetricNamesResponse{Data: out}, nil
	})
}

func sizeParts(in []monitor.SizePart) []*customerv1.SizePart {
	out := make([]*customerv1.SizePart, len(in))
	for i, p := range in {
		out[i] = &customerv1.SizePart{Name: p.Name, Download: p.Download, Install: p.Install}
	}
	return out
}

func (h monitoringRPC) ListBuildSizes(ctx context.Context, r *connect.Request[customerv1.ListBuildSizesRequest]) (*connect.Response[customerv1.ListBuildSizesResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListBuildSizesRequest) (*customerv1.ListBuildSizesResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		rows, err := h.orgs.ListBuildSizes(ctx, tenancy.IdentityActor(me), orgID, appID)
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListBuildSizesData{}
		for _, b := range rows {
			out.Builds = append(out.Builds, &customerv1.BuildSize{Platform: b.Platform, AppVersion: b.AppVersion, AppBuild: b.AppBuild, Format: b.Size.Format,
				Download: b.Size.Download, Install: b.Size.Install, Categories: sizeParts(b.Size.Categories), Files: sizeParts(b.Size.Files),
				UpdateTime: timestamppb.New(b.UpdatedAt), PrevVersion: b.PrevVersion, PrevBuild: b.PrevBuild, PrevDownload: b.PrevDownload, PrevInstall: b.PrevInstall})
		}
		return &customerv1.ListBuildSizesResponse{Data: out}, nil
	})
}
