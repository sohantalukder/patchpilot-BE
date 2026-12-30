package customer

import (
	"context"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// appRPC serves AppService for the customer dashboard. It shares
// organizationRPC's session caller and error mapping.
type appRPC organizationRPC

var platformNames = map[customerv1.Platform]string{customerv1.Platform_PLATFORM_ANDROID: "android", customerv1.Platform_PLATFORM_IOS: "ios"}

func platformProto(name string) customerv1.Platform {
	for p, n := range platformNames {
		if n == name {
			return p
		}
	}
	return customerv1.Platform_PLATFORM_UNSPECIFIED
}

func (h appRPC) CreateApp(ctx context.Context, r *connect.Request[customerv1.CreateAppRequest]) (*connect.Response[customerv1.CreateAppResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.CreateAppRequest) (*customerv1.CreateAppResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		platforms, err := platformMap(m.GetPlatforms())
		if err != nil {
			return nil, err
		}
		app, err := h.orgs.CreateApp(ctx, tenancy.IdentityActor(me), orgID, tenancy.NewApp{
			Name: m.GetName(), Slug: m.GetSlug(), Framework: frameworkNames[m.GetFramework()], Platforms: platforms,
		})
		if err != nil {
			return nil, err
		}
		return &customerv1.CreateAppResponse{Data: &customerv1.CreateAppData{App: appProto(app)}}, nil
	})
}

func (h appRPC) ListApps(ctx context.Context, r *connect.Request[customerv1.ListAppsRequest]) (*connect.Response[customerv1.ListAppsResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListAppsRequest) (*customerv1.ListAppsResponse, error) {
		orgID, err := parseID(m.GetOrganizationId())
		if err != nil {
			return nil, err
		}
		apps, next, err := h.orgs.ListApps(ctx, tenancy.IdentityActor(me), orgID, platformNames[m.GetPlatform()], pageOf(m))
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListAppsResponse{Data: &customerv1.ListAppsData{NextPageToken: next}}
		for _, a := range apps {
			out.Data.Apps = append(out.Data.Apps, appProto(a))
		}
		return out, nil
	})
}

func (h appRPC) GetApp(ctx context.Context, r *connect.Request[customerv1.GetAppRequest]) (*connect.Response[customerv1.GetAppResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetAppRequest) (*customerv1.GetAppResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		app, err := h.orgs.GetApp(ctx, tenancy.IdentityActor(me), orgID, appID)
		if err != nil {
			return nil, err
		}
		return &customerv1.GetAppResponse{Data: &customerv1.GetAppData{App: appProto(app)}}, nil
	})
}

func (h appRPC) ListRuntimes(ctx context.Context, r *connect.Request[customerv1.ListRuntimesRequest]) (*connect.Response[customerv1.ListRuntimesResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListRuntimesRequest) (*customerv1.ListRuntimesResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		runtimes, next, err := h.orgs.ListRuntimes(ctx, tenancy.IdentityActor(me), orgID, appID, pageOf(m))
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListRuntimesResponse{Data: &customerv1.ListRuntimesData{NextPageToken: next}}
		for _, rt := range runtimes {
			out.Data.Runtimes = append(out.Data.Runtimes, &customerv1.Runtime{
				Id: rt.ID.String(), Platform: platformProto(rt.Platform), Fingerprint: rt.Fingerprint, FrameworkVersion: rt.FrameworkVersion,
				EngineVersion: rt.EngineVersion, BuildVariant: rt.BuildVariant, ReleaseCount: int32(rt.ReleaseCount), CreateTime: timestamppb.New(rt.CreatedAt),
			})
		}
		return out, nil
	})
}

func (h appRPC) ListReleases(ctx context.Context, r *connect.Request[customerv1.ListReleasesRequest]) (*connect.Response[customerv1.ListReleasesResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListReleasesRequest) (*customerv1.ListReleasesResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		releases, next, err := h.orgs.ListReleases(ctx, tenancy.IdentityActor(me), orgID, appID, pageOf(m))
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListReleasesResponse{Data: &customerv1.ListReleasesData{NextPageToken: next}}
		for _, rel := range releases {
			out.Data.Releases = append(out.Data.Releases, &customerv1.Release{
				Id: rel.ID.String(), Platform: platformProto(rel.Platform), Version: rel.Version, Build: rel.Build,
				RuntimeId: rel.RuntimeID.String(), Fingerprint: rel.Fingerprint, RegisteredByToken: rel.CreatedBy == "api_token",
				CreateTime: timestamppb.New(rel.CreatedAt),
			})
		}
		return out, nil
	})
}

func orgAndApp(org, app string) (uuid.UUID, uuid.UUID, error) {
	orgID, err := parseID(org)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	appID, err := parseID(app)
	return orgID, appID, err
}

func appProto(a tenancy.App) *customerv1.App {
	out := &customerv1.App{Id: a.ID.String(), Name: a.Name, Slug: a.Slug, Framework: frameworkProto(a.Framework), CreateTime: timestamppb.New(a.CreatedAt), RecordCountry: a.RecordCountry, DeleteTime: optTimestamp(a.DeleteAfter)}
	for _, name := range []string{"android", "ios"} {
		if id, ok := a.Platforms[name]; ok {
			out.Platforms = append(out.Platforms, &customerv1.AppPlatform{Platform: platformProto(name), StoreId: id})
		}
	}
	for _, c := range a.Channels {
		out.Channels = append(out.Channels, &customerv1.Channel{Id: c.ID.String(), Name: c.Name, Protected: c.Protected, CreateTime: timestamppb.New(c.CreatedAt)})
	}
	return out
}

func (h appRPC) SetChannelApproval(ctx context.Context, r *connect.Request[customerv1.SetChannelApprovalRequest]) (*connect.Response[customerv1.SetChannelApprovalResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.SetChannelApprovalRequest) (*customerv1.SetChannelApprovalResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		channelID, err := parseID(m.GetChannelId())
		if err != nil {
			return nil, err
		}
		a, err := h.orgs.SetChannelApproval(ctx, me, orgID, appID, channelID, m.GetApprovalRequired())
		if err != nil {
			return nil, err
		}
		return &customerv1.SetChannelApprovalResponse{Data: &customerv1.SetChannelApprovalData{App: appProto(a)}}, nil
	})
}

// platformMap turns request platforms into platform name -> store ID, refusing unknown or repeated platforms.
func platformMap(in []*customerv1.AppPlatform) (map[string]string, error) {
	platforms := map[string]string{}
	for _, p := range in {
		name, ok := platformNames[p.GetPlatform()]
		if _, dup := platforms[name]; !ok || dup {
			return nil, connect.NewError(connect.CodeInvalidArgument, tenancy.ErrInvalidArgument)
		}
		platforms[name] = p.GetStoreId()
	}
	return platforms, nil
}

func (h appRPC) UpdateApp(ctx context.Context, r *connect.Request[customerv1.UpdateAppRequest]) (*connect.Response[customerv1.UpdateAppResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.UpdateAppRequest) (*customerv1.UpdateAppResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		platforms, err := platformMap(m.GetPlatforms())
		if err != nil {
			return nil, err
		}
		a, err := h.orgs.UpdateApp(ctx, me, orgID, appID, tenancy.AppEdit{Name: m.GetName(), Platforms: platforms})
		if err != nil {
			return nil, err
		}
		return &customerv1.UpdateAppResponse{Data: &customerv1.UpdateAppData{App: appProto(a)}}, nil
	})
}

func (h appRPC) DeleteApp(ctx context.Context, r *connect.Request[customerv1.DeleteAppRequest]) (*connect.Response[customerv1.DeleteAppResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.DeleteAppRequest) (*customerv1.DeleteAppResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		at, err := h.orgs.DeleteApp(ctx, me, orgID, appID, m.GetConfirmName())
		if err != nil {
			return nil, err
		}
		return &customerv1.DeleteAppResponse{Data: &customerv1.DeleteAppData{DeleteTime: timestamppb.New(at)}}, nil
	})
}

func (h appRPC) RestoreApp(ctx context.Context, r *connect.Request[customerv1.RestoreAppRequest]) (*connect.Response[customerv1.RestoreAppResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.RestoreAppRequest) (*customerv1.RestoreAppResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		a, err := h.orgs.RestoreApp(ctx, me, orgID, appID)
		if err != nil {
			return nil, err
		}
		return &customerv1.RestoreAppResponse{Data: &customerv1.RestoreAppData{App: appProto(a)}}, nil
	})
}
