package customer

import (
	"encoding/json"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

// CreateSymbolUpload opens a source map upload for a bundle and presigns it (symbols:write).
func (s server) CreateSymbolUpload(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	var body CreateSymbolUploadRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", "The body must be a CreateSymbolUploadRequest JSON object with no unknown fields.")
		return
	}
	in := tenancy.NewSymbolFile{Kind: string(body.Kind), Platform: string(body.Platform), BundleSHA256: body.BundleSha256, MapSHA256: body.MapSha256,
		SizeBytes: body.SizeBytes}
	if body.AppVersion != nil {
		in.AppVersion = *body.AppVersion
	}
	out, err := s.orgs.CreateSymbolUpload(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, in)
	if s.artifactError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusOK, SymbolFileUpload{SymbolFile: symbolJSON(out.File),
		Upload: PresignedUpload{Method: "PUT", Url: out.Upload.URL, Headers: out.Upload.Headers, ExpireTime: utc(out.Upload.ExpiresAt)}})
}

// CompleteSymbolUpload hands an uploaded map to the worker (symbols:write).
func (s server) CompleteSymbolUpload(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID, bundle string) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	f, err := s.orgs.CompleteSymbolUpload(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, bundle)
	if s.artifactError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusOK, symbolJSON(f))
}

// GetSymbolFile returns a bundle's source map status (apps:read).
func (s server) GetSymbolFile(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID, bundle string) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	f, err := s.orgs.GetSymbolFile(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, bundle)
	if s.artifactError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusOK, symbolJSON(f))
}

func symbolJSON(f tenancy.SymbolFile) SymbolFile {
	out := SymbolFile{BundleSha256: f.BundleSHA256, Kind: SymbolFileKind(f.Kind), Platform: Platform(f.Platform), MapSha256: f.MapSHA256, SizeBytes: f.SizeBytes,
		Status: SymbolFileStatus(f.Status), CreateTime: utc(f.CreatedAt)}
	if f.AppVersion != "" {
		out.AppVersion = &f.AppVersion
	}
	if f.RejectReason != "" {
		out.RejectReason = &f.RejectReason
	}
	if !f.ReadyAt.IsZero() {
		t := utc(f.ReadyAt)
		out.ReadyTime = &t
	}
	return out
}
