package customer

import (
	"encoding/json"
	"errors"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/sohantalukder/patchpilot/internal/domain/artifacts"
	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

// CreateArtifactUpload opens or reuses an artifact and presigns its upload (artifacts:write).
func (s server) CreateArtifactUpload(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	var body CreateArtifactUploadRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", "The body must be a CreateArtifactUploadRequest JSON object with no unknown fields.")
		return
	}
	in, err := s.orgs.CreateArtifactIntent(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, artifacts.Kind(body.Kind), body.Sha256, body.SizeBytes)
	if s.artifactError(w, r, err) {
		return
	}
	out := ArtifactUpload{Artifact: artifactJSON(in.Artifact)}
	if in.Upload != nil {
		out.Upload = &PresignedUpload{Method: "PUT", Url: in.Upload.URL, Headers: in.Upload.Headers, ExpireTime: utc(in.Upload.ExpiresAt)}
	}
	writeJSON(w, r, http.StatusOK, out)
}

// CompleteArtifactUpload queues an uploaded artifact for verification (artifacts:write).
func (s server) CompleteArtifactUpload(w http.ResponseWriter, r *http.Request, appID, artifactID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	a, err := s.orgs.CompleteArtifactUpload(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, artifactID)
	if s.artifactError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusOK, artifactJSON(a))
}

// GetArtifact returns an artifact's status (apps:read).
func (s server) GetArtifact(w http.ResponseWriter, r *http.Request, appID, artifactID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	a, err := s.orgs.GetArtifact(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, artifactID)
	if s.artifactError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusOK, artifactJSON(a))
}

// artifactError answers err if there is one and reports whether it did.
func (s server) artifactError(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, tenancy.ErrInvalidArgument):
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", err.Error())
	case errors.Is(err, tenancy.ErrConflict):
		httpx.WriteProblem(w, r, http.StatusConflict, "conflict", err.Error())
	case errors.Is(err, tenancy.ErrQuotaExceeded):
		httpx.WriteProblem(w, r, http.StatusConflict, "quota_exceeded", err.Error())
	default:
		s.tokenError(w, r, err)
	}
	return true
}

func artifactJSON(a tenancy.Artifact) Artifact {
	out := Artifact{
		Id: a.ID, Kind: ArtifactKind(a.Kind), Sha256: a.SHA256, SizeBytes: a.SizeBytes, Status: ArtifactStatus(a.Status),
		BytecodeVersion: a.BytecodeVersion, CreateTime: utc(a.CreatedAt),
	}
	if a.RejectReason != "" {
		out.RejectReason = &a.RejectReason
	}
	if a.MediaType != "" {
		out.MediaType = &a.MediaType
	}
	if a.ContentType != "" {
		ct := DataResourceContentType(a.ContentType)
		out.ContentType = &ct
	}
	if a.VerifiedAt != nil {
		t := utc(*a.VerifiedAt)
		out.VerifyTime = &t
	}
	return out
}
