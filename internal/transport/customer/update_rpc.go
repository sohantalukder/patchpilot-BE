package customer

import (
	"context"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
)

// ListUpdates lists an app's updates for any member.
func (h appRPC) ListUpdates(ctx context.Context, r *connect.Request[customerv1.ListUpdatesRequest]) (*connect.Response[customerv1.ListUpdatesResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.ListUpdatesRequest) (*customerv1.ListUpdatesResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		list, next, err := h.orgs.ListUpdates(ctx, tenancy.IdentityActor(me), orgID, appID, pageOf(m))
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListUpdatesResponse{Data: &customerv1.ListUpdatesData{NextPageToken: next}}
		for _, u := range list {
			out.Data.Updates = append(out.Data.Updates, updateProto(u))
		}
		return out, nil
	})
}

// GetUpdate returns one update with its files for any member.
func (h appRPC) GetUpdate(ctx context.Context, r *connect.Request[customerv1.GetUpdateRequest]) (*connect.Response[customerv1.GetUpdateResponse], error) {
	return call(ctx, organizationRPC(h), r.Msg, func(me uuid.UUID, m *customerv1.GetUpdateRequest) (*customerv1.GetUpdateResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		updateID, err := parseID(m.GetUpdateId())
		if err != nil {
			return nil, err
		}
		u, err := h.orgs.GetUpdate(ctx, tenancy.IdentityActor(me), orgID, appID, updateID)
		if err != nil {
			return nil, err
		}
		out := &customerv1.GetUpdateResponse{Data: &customerv1.GetUpdateData{Update: updateProto(u)}}
		for _, f := range u.Files {
			out.Data.Files = append(out.Data.Files, &customerv1.UpdateFile{Path: f.Path, ArtifactId: f.ArtifactID.String(), Kind: string(f.Kind),
				Sha256: f.SHA256, SizeBytes: f.SizeBytes, Status: f.Status})
		}
		return out, nil
	})
}

func updateProto(u tenancy.Update) *customerv1.Update {
	out := &customerv1.Update{
		Id: u.ID.String(), Number: int32(u.Number), Platform: platformProto(u.Platform), RuntimeId: u.RuntimeID.String(), Format: u.Format,
		Status: customerv1.UpdateStatus_UPDATE_STATUS_DRAFT, ManifestSha256: u.PayloadSHA256, ArtifactCount: int32(u.ArtifactCount),
		RootVersion: u.RootVersion, SignerKeyIds: u.SignerKeyIDs, CreatedByToken: u.CreatedBy == "api_token", CreateTime: timestamppb.New(u.CreatedAt),
	}
	if u.Status == "signed" {
		out.Status = customerv1.UpdateStatus_UPDATE_STATUS_SIGNED
	}
	if u.SignedAt != nil {
		out.SignTime = timestamppb.New(*u.SignedAt)
	}
	return out
}
