package customer

import (
	"context"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// ListRoots shows an app's signing roots to any member (ADR-0025).
func (h appRPC) ListRoots(ctx context.Context, r *connect.Request[customerv1.ListRootsRequest]) (*connect.Response[customerv1.ListRootsResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListRootsRequest) (*customerv1.ListRootsResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		roots, err := h.orgs.ListRoots(ctx, tenancy.IdentityActor(me), orgID, appID)
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListRootsResponse{Data: &customerv1.ListRootsData{}}
		for _, root := range roots {
			p := &customerv1.SigningRoot{Version: root.Version, CreateTime: timestamppb.New(root.CreatedAt), ExpireTime: timestamppb.New(root.ExpiresAt),
				Current: root.Current, RootThreshold: int32(root.RootThreshold), ContentThreshold: int32(root.ContentThreshold),
				DeploymentThreshold: int32(root.DeployThreshold), DeploymentChannels: root.Channels}
			for _, k := range root.Keys {
				p.Keys = append(p.Keys, &customerv1.SigningKey{KeyId: k.ID, Roles: k.Roles})
			}
			out.Data.Roots = append(out.Data.Roots, p)
		}
		return out, nil
	})
}
