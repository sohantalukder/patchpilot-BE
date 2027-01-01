package customer

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	customerv1 "github.com/sohantalukder/patchpilot/internal/gen/customer/v1"
	"github.com/sohantalukder/patchpilot/internal/signing"
)

// dataRPC serves the Data service for signed-in members (ADR-0028).
type dataRPC struct {
	orgs *tenancy.Service
	log  *slog.Logger
}

func (h dataRPC) rpc() organizationRPC { return organizationRPC(h) }

func (h dataRPC) ListSchemas(ctx context.Context, r *connect.Request[customerv1.ListSchemasRequest]) (*connect.Response[customerv1.ListSchemasResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.ListSchemasRequest) (*customerv1.ListSchemasResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		list, next, err := h.orgs.ListDataSchemas(ctx, tenancy.IdentityActor(me), orgID, appID, pageOf(m))
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListSchemasResponse{Data: &customerv1.ListSchemasData{NextPageToken: next}}
		for _, sc := range list {
			out.Data.Schemas = append(out.Data.Schemas, schemaProto(sc))
		}
		return out, nil
	})
}

func (h dataRPC) GetSchema(ctx context.Context, r *connect.Request[customerv1.GetSchemaRequest]) (*connect.Response[customerv1.GetSchemaResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.GetSchemaRequest) (*customerv1.GetSchemaResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		sc, err := h.orgs.GetDataSchema(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetSchema().GetName(), int(m.GetSchema().GetMajor()))
		if err != nil {
			return nil, err
		}
		return &customerv1.GetSchemaResponse{Data: &customerv1.GetSchemaData{Schema: schemaProto(sc)}}, nil
	})
}

func (h dataRPC) CreateSchema(ctx context.Context, r *connect.Request[customerv1.CreateSchemaRequest]) (*connect.Response[customerv1.CreateSchemaResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.CreateSchemaRequest) (*customerv1.CreateSchemaResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		sc, err := h.orgs.CreateDataSchema(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetSchema().GetName(), int(m.GetSchema().GetMajor()), []byte(m.GetKeysJson()))
		if err != nil {
			return nil, err
		}
		return &customerv1.CreateSchemaResponse{Data: &customerv1.CreateSchemaData{Schema: schemaProto(sc)}}, nil
	})
}

func (h dataRPC) ListRevisions(ctx context.Context, r *connect.Request[customerv1.ListRevisionsRequest]) (*connect.Response[customerv1.ListRevisionsResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.ListRevisionsRequest) (*customerv1.ListRevisionsResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		list, next, err := h.orgs.ListDataRevisions(ctx, tenancy.IdentityActor(me), orgID, appID, pageOf(m))
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListRevisionsResponse{Data: &customerv1.ListRevisionsData{NextPageToken: next}}
		for _, rev := range list {
			out.Data.Revisions = append(out.Data.Revisions, revisionProto(rev))
		}
		return out, nil
	})
}

func (h dataRPC) GetRevision(ctx context.Context, r *connect.Request[customerv1.GetRevisionRequest]) (*connect.Response[customerv1.GetRevisionResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.GetRevisionRequest) (*customerv1.GetRevisionResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		rev, err := h.orgs.GetDataRevision(ctx, tenancy.IdentityActor(me), orgID, appID, int(m.GetNumber()))
		if err != nil {
			return nil, err
		}
		data := &customerv1.GetRevisionData{Revision: revisionProto(rev), FlagsJson: "[]"}
		if man := rev.Manifest; man != nil {
			for key, v := range man.Config {
				data.Config = append(data.Config, &customerv1.DataConfigEntry{Key: key, Type: v.Type, ValueJson: string(v.Value)})
			}
			slices.SortFunc(data.Config, func(a, b *customerv1.DataConfigEntry) int { return strings.Compare(a.Key, b.Key) })
			if flags, err := json.Marshal(man.Flags); err == nil {
				data.FlagsJson = string(flags)
			}
			for _, res := range man.Resources {
				data.Resources = append(data.Resources, &customerv1.DataRevisionResource{Path: res.Path, ContentType: res.ContentType, Sha256: res.SHA256, SizeBytes: res.SizeBytes})
			}
			for _, sc := range rev.Screens {
				data.Screens = append(data.Screens, &customerv1.DataScreen{Path: sc.Path, ResolvedJson: sc.Resolved, Failure: sc.Failure})
			}
		}
		return &customerv1.GetRevisionResponse{Data: data}, nil
	})
}

func (h dataRPC) CreateRevisionDraft(ctx context.Context, r *connect.Request[customerv1.CreateRevisionDraftRequest]) (*connect.Response[customerv1.CreateRevisionDraftResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.CreateRevisionDraftRequest) (*customerv1.CreateRevisionDraftResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		in := tenancy.NewDataRevision{Platform: platformNames[m.GetPlatform()], Values: []byte(m.GetValuesJson()), Flags: []byte(m.GetFlagsJson()),
			Schema: signing.SchemaRef{Name: m.GetSchema().GetName(), Major: int(m.GetSchema().GetMajor())}}
		for _, res := range m.GetResources() {
			id, err := parseID(res.GetResourceId())
			if err != nil {
				return nil, err
			}
			in.Resources = append(in.Resources, tenancy.DataResourceRef{Path: res.GetPath(), ArtifactID: id})
		}
		rev, err := h.orgs.DraftDataRevision(ctx, tenancy.IdentityActor(me), orgID, appID, in)
		if err != nil {
			return nil, err
		}
		return &customerv1.CreateRevisionDraftResponse{Data: &customerv1.CreateRevisionDraftData{Revision: revisionProto(rev)}}, nil
	})
}

func (h dataRPC) ListResources(ctx context.Context, r *connect.Request[customerv1.ListResourcesRequest]) (*connect.Response[customerv1.ListResourcesResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.ListResourcesRequest) (*customerv1.ListResourcesResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		list, next, err := h.orgs.ListDataResources(ctx, tenancy.IdentityActor(me), orgID, appID, pageOf(m))
		if err != nil {
			return nil, err
		}
		out := &customerv1.ListResourcesResponse{Data: &customerv1.ListResourcesData{NextPageToken: next}}
		for _, a := range list {
			out.Data.Resources = append(out.Data.Resources, resourceProto(a))
		}
		return out, nil
	})
}

func (h dataRPC) CreateResourceUpload(ctx context.Context, r *connect.Request[customerv1.CreateResourceUploadRequest]) (*connect.Response[customerv1.CreateResourceUploadResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.CreateResourceUploadRequest) (*customerv1.CreateResourceUploadResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		in, err := h.orgs.CreateDataResourceIntent(ctx, tenancy.IdentityActor(me), orgID, appID, m.GetFileName(), m.GetContentType(), m.GetSha256(), m.GetSizeBytes())
		if err != nil {
			return nil, err
		}
		data := &customerv1.CreateResourceUploadData{Resource: resourceProto(in.Artifact)}
		if in.Upload != nil {
			data.Upload = &customerv1.ResourceUpload{Url: in.Upload.URL, Headers: in.Upload.Headers, ExpireTime: timestamppb.New(in.Upload.ExpiresAt)}
		}
		return &customerv1.CreateResourceUploadResponse{Data: data}, nil
	})
}

func (h dataRPC) CompleteResourceUpload(ctx context.Context, r *connect.Request[customerv1.CompleteResourceUploadRequest]) (*connect.Response[customerv1.CompleteResourceUploadResponse], error) {
	return call(ctx, h.rpc(), r.Msg, func(me uuid.UUID, m *customerv1.CompleteResourceUploadRequest) (*customerv1.CompleteResourceUploadResponse, error) {
		orgID, appID, err := orgAndApp(m.GetOrganizationId(), m.GetAppId())
		if err != nil {
			return nil, err
		}
		id, err := parseID(m.GetResourceId())
		if err != nil {
			return nil, err
		}
		a, err := h.orgs.CompleteDataResourceUpload(ctx, tenancy.IdentityActor(me), orgID, appID, id)
		if err != nil {
			return nil, err
		}
		return &customerv1.CompleteResourceUploadResponse{Data: &customerv1.CompleteResourceUploadData{Resource: resourceProto(a)}}, nil
	})
}

func schemaProto(sc tenancy.DataSchema) *customerv1.DataSchema {
	keys, _ := sc.KeysJSON()
	return &customerv1.DataSchema{Name: sc.Name, Major: int32(sc.Major), KeysJson: string(keys), CreateTime: timestamppb.New(sc.CreatedAt)}
}

func revisionProto(rev tenancy.DataRevision) *customerv1.DataRevision {
	out := &customerv1.DataRevision{Number: int32(rev.Number), Platform: platformProto(rev.Platform),
		Schema: &customerv1.DataSchemaRef{Name: rev.Schema.Name, Major: int32(rev.Schema.Major)}, Status: customerv1.DataRevisionStatus_DATA_REVISION_STATUS_DRAFT,
		PayloadSha256: rev.PayloadSHA256, CreatedByToken: rev.CreatedBy == "api_token", CreateTime: timestamppb.New(rev.CreatedAt), SignerKeyIds: rev.SignerKeyIDs}
	if rev.Status == "signed" {
		out.Status = customerv1.DataRevisionStatus_DATA_REVISION_STATUS_SIGNED
	}
	if rev.SignedAt != nil {
		out.SignTime = timestamppb.New(*rev.SignedAt)
	}
	return out
}

func resourceProto(a tenancy.Artifact) *customerv1.DataResource {
	return &customerv1.DataResource{Id: a.ID.String(), ContentType: a.ContentType, Sha256: a.SHA256, SizeBytes: a.SizeBytes, Status: a.Status,
		RejectReason: a.RejectReason, CreateTime: timestamppb.New(a.CreatedAt)}
}
