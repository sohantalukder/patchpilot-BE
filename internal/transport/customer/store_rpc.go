package customer

import (
	"context"
	"log/slog"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/sohantalukder/patchpilot/internal/domain/storerelease"
	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/gen/customer/v1/customerv1connect"
	"github.com/sohantalukder/patchpilot/internal/platform/opslog"
	"github.com/sohantalukder/patchpilot/internal/transport/websession"
)

// storeRPC implements customer.v1.Store (ADR-0031).
type storeRPC struct {
	orgs *tenancy.Service
	log  *slog.Logger
}

var _ customerv1connect.StoreHandler = storeRPC{}

func (h storeRPC) ListStoreReleases(ctx context.Context, r *connect.Request[customerv1.ListStoreReleasesRequest]) (*connect.Response[customerv1.ListStoreReleasesResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListStoreReleasesRequest) (*customerv1.ListStoreReleasesResponse, error) {
		orgID, appID, err := parseIDs(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		list, next, err := h.orgs.ListStoreReleases(ctx, tenancy.IdentityActor(me), orgID, appID, pageOf(m))
		if err != nil {
			return nil, err
		}
		data := &customerv1.ListStoreReleasesData{NextPageToken: next}
		for _, rel := range list {
			data.Releases = append(data.Releases, storeReleaseProto(rel))
		}
		return &customerv1.ListStoreReleasesResponse{Data: data}, nil
	})
}

func (h storeRPC) ListStoreConnections(ctx context.Context, r *connect.Request[customerv1.ListStoreConnectionsRequest]) (*connect.Response[customerv1.ListStoreConnectionsResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListStoreConnectionsRequest) (*customerv1.ListStoreConnectionsResponse, error) {
		orgID, appID, err := parseIDs(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		list, err := h.orgs.ListStoreConnections(ctx, tenancy.IdentityActor(me), orgID, appID)
		if err != nil {
			return nil, err
		}
		data := &customerv1.ListStoreConnectionsData{KeysEnabled: h.orgs.StoreKeysEnabled()}
		for _, c := range list {
			data.Connections = append(data.Connections, storeConnectionProto(c))
		}
		return &customerv1.ListStoreConnectionsResponse{Data: data}, nil
	})
}

func (h storeRPC) ConnectStore(ctx context.Context, r *connect.Request[customerv1.ConnectStoreRequest]) (*connect.Response[customerv1.ConnectStoreResponse], error) {
	opslog.OmitRequestBody(ctx) // the store key
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ConnectStoreRequest) (*customerv1.ConnectStoreResponse, error) {
		orgID, appID, err := parseIDs(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		var key tenancy.StoreKey
		if p := m.GetPlay(); p != nil {
			key.PlayServiceAccount = p.GetServiceAccountJson()
		}
		if a := m.GetAppStore(); a != nil {
			key.AppStore = &storerelease.AppStoreKey{IssuerID: a.GetIssuerId(), KeyID: a.GetKeyId(), P8: string(a.GetP8())}
		}
		c, err := h.orgs.ConnectStore(ctx, me, orgID, appID, platformNames[m.GetPlatform()], key)
		if err != nil {
			return nil, err
		}
		return &customerv1.ConnectStoreResponse{Data: &customerv1.ConnectStoreData{Connection: storeConnectionProto(c)}}, nil
	})
}

func (h storeRPC) DisconnectStore(ctx context.Context, r *connect.Request[customerv1.DisconnectStoreRequest]) (*connect.Response[customerv1.DisconnectStoreResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.DisconnectStoreRequest) (*customerv1.DisconnectStoreResponse, error) {
		orgID, appID, err := parseIDs(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		c, err := h.orgs.DisconnectStore(ctx, me, orgID, appID, platformNames[m.GetPlatform()])
		if err != nil {
			return nil, err
		}
		return &customerv1.DisconnectStoreResponse{Data: &customerv1.DisconnectStoreData{Connection: storeConnectionProto(c)}}, nil
	})
}

func (h storeRPC) SetStoreProductionApproval(ctx context.Context, r *connect.Request[customerv1.SetStoreProductionApprovalRequest]) (*connect.Response[customerv1.SetStoreProductionApprovalResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.SetStoreProductionApprovalRequest) (*customerv1.SetStoreProductionApprovalResponse, error) {
		orgID, appID, err := parseIDs(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		c, err := h.orgs.SetStoreProductionApproval(ctx, me, orgID, appID, platformNames[m.GetPlatform()], m.GetRequired())
		if err != nil {
			return nil, err
		}
		return &customerv1.SetStoreProductionApprovalResponse{Data: &customerv1.SetStoreProductionApprovalData{Connection: storeConnectionProto(c)}}, nil
	})
}

func (h storeRPC) SyncStore(ctx context.Context, r *connect.Request[customerv1.SyncStoreRequest]) (*connect.Response[customerv1.SyncStoreResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.SyncStoreRequest) (*customerv1.SyncStoreResponse, error) {
		orgID, appID, err := parseIDs(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		return &customerv1.SyncStoreResponse{Data: &customerv1.SyncStoreData{}}, h.orgs.SyncStore(ctx, me, orgID, appID, platformNames[m.GetPlatform()])
	})
}

func (h storeRPC) QueueStoreAction(ctx context.Context, r *connect.Request[customerv1.QueueStoreActionRequest]) (*connect.Response[customerv1.QueueStoreActionResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.QueueStoreActionRequest) (*customerv1.QueueStoreActionResponse, error) {
		orgID, appID, err := parseIDs(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		a, err := h.orgs.QueueStoreAction(ctx, me, orgID, appID, actionFromProto(m.GetAction()))
		if err != nil {
			return nil, err
		}
		return &customerv1.QueueStoreActionResponse{Data: &customerv1.QueueStoreActionData{Action: storeActionProto(a, me)}}, nil
	})
}

func (h storeRPC) ListStoreActions(ctx context.Context, r *connect.Request[customerv1.ListStoreActionsRequest]) (*connect.Response[customerv1.ListStoreActionsResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListStoreActionsRequest) (*customerv1.ListStoreActionsResponse, error) {
		orgID, appID, err := parseIDs(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		list, next, err := h.orgs.ListStoreActions(ctx, tenancy.IdentityActor(me), orgID, appID, pageOf(m))
		if err != nil {
			return nil, err
		}
		data := &customerv1.ListStoreActionsData{NextPageToken: next}
		for _, a := range list {
			data.Actions = append(data.Actions, storeActionProto(a, me))
		}
		return &customerv1.ListStoreActionsResponse{Data: data}, nil
	})
}

func (h storeRPC) DecideStoreAction(ctx context.Context, r *connect.Request[customerv1.DecideStoreActionRequest]) (*connect.Response[customerv1.DecideStoreActionResponse], error) {
	caller, err := websession.CallerFrom(ctx)
	if err != nil {
		return nil, err
	}
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.DecideStoreActionRequest) (*customerv1.DecideStoreActionResponse, error) {
		orgID, appID, id, err := deploymentIDs(m.GetOrganizationId(), m.GetAppId(), m.GetActionId())
		if err != nil {
			return nil, err
		}
		a, err := h.orgs.DecideStoreAction(ctx, me, caller.Identity.AuthTime, orgID, appID, id, m.GetApprovalDigest(), m.GetApprove())
		if err != nil {
			return nil, err
		}
		return &customerv1.DecideStoreActionResponse{Data: &customerv1.DecideStoreActionData{Action: storeActionProto(a, me)}}, nil
	})
}

func actionFromProto(in *customerv1.StoreActionInput) storerelease.Action {
	a := storerelease.Action{Platform: platformNames[in.GetPlatform()], Op: in.GetOp(), Track: in.GetTrack(), VersionCodes: in.GetVersionCodes(),
		UserFraction: in.GetUserFraction(), AppVersion: in.GetAppVersion(), Build: in.GetBuild(), Phased: in.GetPhased()}
	if in.GetHasInAppUpdatePriority() {
		p := int64(in.GetInAppUpdatePriority())
		a.Priority = &p
	}
	return a
}

func actionToProto(a storerelease.Action) *customerv1.StoreActionInput {
	out := &customerv1.StoreActionInput{Platform: platformProto(a.Platform), Op: a.Op, Track: a.Track, VersionCodes: a.VersionCodes,
		UserFraction: a.UserFraction, AppVersion: a.AppVersion, Build: a.Build, Phased: a.Phased}
	if a.Priority != nil {
		out.HasInAppUpdatePriority, out.InAppUpdatePriority = true, int32(*a.Priority)
	}
	return out
}

func storeActionProto(a tenancy.StoreAction, me uuid.UUID) *customerv1.StoreAction {
	out := &customerv1.StoreAction{Id: a.ID.String(), Action: actionToProto(a.Action), CanonicalRequest: string(a.Request), ApprovalDigest: a.Digest,
		Production: a.Production, ApprovalRequired: a.ApprovalRequired, Runner: a.Runner, State: a.State,
		RequestedByToken: a.RequestedBy == "api_token", RequestedByMe: a.RequestedByIdentity == me, Result: a.Result,
		ExpireTime: timestamppb.New(a.ExpiresAt), CreateTime: timestamppb.New(a.CreatedAt)}
	if a.DecidedAt != nil {
		out.DecideTime = timestamppb.New(*a.DecidedAt)
	}
	if a.FinishedAt != nil {
		out.FinishTime = timestamppb.New(*a.FinishedAt)
	}
	return out
}

func storeReleaseProto(r tenancy.StoreRelease) *customerv1.StoreRelease {
	out := &customerv1.StoreRelease{Id: r.ID.String(), Platform: platformProto(r.Platform), Version: r.Version, Build: r.Build,
		StoreBuildId: r.StoreBuildID, Track: r.Track, Status: r.Status, RolloutFraction: r.RolloutFraction, PhasedState: r.PhasedState,
		ReviewState: r.ReviewState, Source: r.Source, UpdateTime: timestamppb.New(r.UpdatedAt), CreateTime: timestamppb.New(r.CreatedAt)}
	if r.PhasedDay != nil {
		out.PhasedDay = int32(*r.PhasedDay)
	}
	if r.Priority != nil {
		out.HasInAppUpdatePriority, out.InAppUpdatePriority = true, int32(*r.Priority)
	}
	return out
}

func storeConnectionProto(c tenancy.StoreConnection) *customerv1.StoreConnection {
	return &customerv1.StoreConnection{Platform: platformProto(c.Platform), Kind: c.Kind, Status: c.Status, CredentialHint: c.CredentialHint,
		CredentialSetTime: optTimestamp(c.CredentialSetAt), LastError: c.LastError, LastCheckTime: optTimestamp(c.LastCheckedAt),
		LastSyncTime: optTimestamp(c.LastSyncedAt), ProductionApproval: c.ProductionApproval}
}
