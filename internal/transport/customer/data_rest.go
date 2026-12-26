package customer

import (
	"encoding/base64"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	"github.com/sohantalukder/patchpilot/internal/signing"
)

// ListDataSchemas lists an app's data schemas (data:read).
func (s server) ListDataSchemas(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	list, _, err := s.orgs.ListDataSchemas(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, restPage)
	if s.signingError(w, r, err) {
		return
	}
	out := DataSchemaList{Schemas: []DataSchema{}}
	for _, sc := range list {
		out.Schemas = append(out.Schemas, schemaJSON(sc))
	}
	writeJSON(w, r, http.StatusOK, out)
}

// CreateDataSchema stores a new schema major (data:write).
func (s server) CreateDataSchema(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	var body CreateDataSchemaRequest
	if !decodeStrict(w, r, &body, "CreateDataSchemaRequest") {
		return
	}
	sc, err := s.orgs.CreateDataSchema(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, body.Name, body.Major, body.Keys)
	if s.signingError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusCreated, schemaJSON(sc))
}

// GetDataSchema returns one schema major (data:read).
func (s server) GetDataSchema(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID, name string, major int) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	sc, err := s.orgs.GetDataSchema(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, name, major)
	if s.signingError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusOK, schemaJSON(sc))
}

// ListDataRevisions lists an app's revisions (data:read).
func (s server) ListDataRevisions(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	list, _, err := s.orgs.ListDataRevisions(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, restPage)
	if s.signingError(w, r, err) {
		return
	}
	out := DataRevisionList{Revisions: []DataRevision{}}
	for _, rev := range list {
		out.Revisions = append(out.Revisions, revisionJSON(rev))
	}
	writeJSON(w, r, http.StatusOK, out)
}

// DraftDataRevision stores a draft with its server-built manifest (data:write).
func (s server) DraftDataRevision(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	var body DraftDataRevisionRequest
	if !decodeStrict(w, r, &body, "DraftDataRevisionRequest") {
		return
	}
	in := tenancy.NewDataRevision{Platform: string(body.Platform), Schema: signing.SchemaRef{Name: body.Schema.Name, Major: body.Schema.Major}}
	if body.Values != nil {
		in.Values = *body.Values
	}
	if body.Flags != nil {
		in.Flags = *body.Flags
	}
	for _, res := range ptrSlice(body.Resources) {
		in.Resources = append(in.Resources, tenancy.DataResourceRef{Path: res.Path, ArtifactID: res.ArtifactId})
	}
	rev, err := s.orgs.DraftDataRevision(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, in)
	if s.signingError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusCreated, revisionJSON(rev))
}

// GetDataRevision returns a revision with its payload (data:read).
func (s server) GetDataRevision(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID, number int) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	rev, err := s.orgs.GetDataRevision(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, number)
	if s.signingError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusOK, revisionJSON(rev))
}

// SignDataRevision accepts the content key's signature of a draft (data:write).
func (s server) SignDataRevision(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID, number int) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	body, ok := rawBody(w, r, signing.MaxDataEnvelope)
	if !ok {
		return
	}
	rev, err := s.orgs.SignDataRevision(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, number, body)
	if s.signingError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusOK, revisionJSON(rev))
}

// ListDataResources lists an app's data resources (data:read).
func (s server) ListDataResources(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	list, _, err := s.orgs.ListDataResources(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, restPage)
	if s.signingError(w, r, err) {
		return
	}
	out := DataResourceList{Resources: []Artifact{}}
	for _, a := range list {
		out.Resources = append(out.Resources, artifactJSON(a))
	}
	writeJSON(w, r, http.StatusOK, out)
}

// CreateDataResourceUpload opens or reuses a data resource and presigns its upload (data:write).
func (s server) CreateDataResourceUpload(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	var body CreateDataResourceUploadRequest
	if !decodeStrict(w, r, &body, "CreateDataResourceUploadRequest") {
		return
	}
	in, err := s.orgs.CreateDataResourceIntent(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, body.FileName, string(body.ContentType), body.Sha256, body.SizeBytes)
	if s.artifactError(w, r, err) {
		return
	}
	out := ArtifactUpload{Artifact: artifactJSON(in.Artifact)}
	if in.Upload != nil {
		out.Upload = &PresignedUpload{Method: "PUT", Url: in.Upload.URL, Headers: in.Upload.Headers, ExpireTime: utc(in.Upload.ExpiresAt)}
	}
	writeJSON(w, r, http.StatusOK, out)
}

// CompleteDataResourceUpload queues an uploaded data resource for verification (data:write).
func (s server) CompleteDataResourceUpload(w http.ResponseWriter, r *http.Request, appID, artifactID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	a, err := s.orgs.CompleteDataResourceUpload(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, artifactID)
	if s.artifactError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusOK, artifactJSON(a))
}

func schemaJSON(sc tenancy.DataSchema) DataSchema {
	keys, _ := sc.KeysJSON()
	return DataSchema{Name: sc.Name, Major: sc.Major, Keys: keys, CreateTime: utc(sc.CreatedAt)}
}

func revisionJSON(rev tenancy.DataRevision) DataRevision {
	out := DataRevision{Id: rev.ID, Number: rev.Number, Platform: Platform(rev.Platform), Schema: DataSchemaRef{Name: rev.Schema.Name, Major: rev.Schema.Major},
		Status: DataRevisionStatus(rev.Status), PayloadSha256: rev.PayloadSHA256, CreatedBy: DataRevisionCreatedBy(rev.CreatedBy),
		CreateTime: utc(rev.CreatedAt), Envelope: envelopeJSON(rev.Envelope)}
	if rev.Payload != nil {
		p := base64.StdEncoding.EncodeToString(rev.Payload)
		out.Payload = &p
	}
	if rev.Status == "signed" {
		out.RootVersion, out.SignerKeyIds = &rev.RootVersion, &rev.SignerKeyIDs
	}
	if rev.SignedAt != nil {
		t := utc(*rev.SignedAt)
		out.SignTime = &t
	}
	return out
}

func ptrSlice[T any](p *[]T) []T {
	if p == nil {
		return nil
	}
	return *p
}
