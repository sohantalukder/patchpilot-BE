package customer

import (
	"encoding/json"
	"errors"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

// CreateSymbolUpload opens a symbol file upload for a debug ID and presigns it (symbols:write).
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
	in := tenancy.NewSymbolFile{Kind: string(body.Kind), Platform: string(body.Platform), MapSHA256: body.MapSha256, SizeBytes: body.SizeBytes}
	switch {
	case body.DebugId != nil && body.BundleSha256 != nil && *body.DebugId != *body.BundleSha256:
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", "debugId and bundleSha256 differ; give one of the two.")
		return
	case body.DebugId != nil:
		in.DebugID = *body.DebugId
	case body.BundleSha256 != nil && body.Kind == JsSourceMap:
		in.DebugID = *body.BundleSha256
	}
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

// CompleteSymbolUpload hands an uploaded symbol file to the worker (symbols:write).
func (s server) CompleteSymbolUpload(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID, debugID string, params CompleteSymbolUploadParams) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	f, err := s.orgs.CompleteSymbolUpload(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, symbolKind(params.Kind), debugID)
	if s.artifactError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusOK, symbolJSON(f))
}

// GetSymbolFile returns a symbol file's status (apps:read).
func (s server) GetSymbolFile(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID, debugID string, params GetSymbolFileParams) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	f, err := s.orgs.GetSymbolFile(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, symbolKind(params.Kind), debugID)
	if s.artifactError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusOK, symbolJSON(f))
}

// symbolKind is the kind a status call asks about; js_source_map when absent.
func symbolKind(k *SymbolFileKind) string {
	if k == nil {
		return string(JsSourceMap)
	}
	return string(*k)
}

func symbolJSON(f tenancy.SymbolFile) SymbolFile {
	out := SymbolFile{DebugId: f.DebugID, Kind: SymbolFileKind(f.Kind), Platform: Platform(f.Platform), MapSha256: f.MapSHA256, SizeBytes: f.SizeBytes,
		Status: SymbolFileStatus(f.Status), CreateTime: utc(f.CreatedAt)}
	if f.Kind == string(JsSourceMap) {
		out.BundleSha256 = &f.DebugID
	}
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

// maxPackagesBody is the largest packages upload: 2,000 packages fit with room to spare.
const maxPackagesBody = 1 << 20

// PutBuildPackages saves the packages an app build was made with (symbols:write, ADR-0042 §6).
func (s server) PutBuildPackages(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	var body PutBuildPackagesRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPackagesBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			httpx.WriteProblem(w, r, http.StatusRequestEntityTooLarge, "too_large", "A packages upload is at most 1 MiB.")
			return
		}
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", "The body must be a PutBuildPackagesRequest JSON object with no unknown fields.")
		return
	}
	list := make([]monitor.Package, len(body.Packages))
	for i, x := range body.Packages {
		list[i] = monitor.Package{Name: x.Name, Version: x.Version}
	}
	n, err := s.orgs.PutBuildPackages(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, string(body.Platform), body.AppVersion, body.AppBuild, list)
	if s.artifactError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusOK, BuildPackagesSaved{Packages: n})
}

// maxCommitsBody is the largest commits upload: 500 commits of 100 paths fit.
const maxCommitsBody = 2 << 20

// PutReleaseCommits saves the commits an app build was made from (symbols:write, ADR-0052 §2).
func (s server) PutReleaseCommits(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	var body PutReleaseCommitsRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCommitsBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			httpx.WriteProblem(w, r, http.StatusRequestEntityTooLarge, "too_large", "A commits upload is at most 2 MiB.")
			return
		}
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", "The body must be a PutReleaseCommitsRequest JSON object with no unknown fields.")
		return
	}
	list := make([]monitor.Commit, len(body.Commits))
	for i, c := range body.Commits {
		list[i] = monitor.Commit{SHA: c.Sha, Author: c.Author, Time: c.Time, Subject: c.Subject, Files: c.Files}
	}
	n, err := s.orgs.PutReleaseCommits(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, string(body.Platform), body.AppVersion, body.AppBuild, list)
	if s.artifactError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusOK, ReleaseCommitsSaved{Commits: n})
}

// PutBuildSize saves a build's size summary (symbols:write, ADR-0055).
func (s server) PutBuildSize(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	var body PutBuildSizeRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			httpx.WriteProblem(w, r, http.StatusRequestEntityTooLarge, "too_large", "A size summary is at most 256 KiB.")
			return
		}
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", "The body must be a PutBuildSizeRequest JSON object with no unknown fields.")
		return
	}
	parts := func(in []SizePart) []monitor.SizePart {
		out := make([]monitor.SizePart, len(in))
		for i, x := range in {
			out[i] = monitor.SizePart{Name: x.Name, Download: x.Download, Install: x.Install}
		}
		return out
	}
	err := s.orgs.PutBuildSize(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, string(body.Platform), body.AppVersion, body.AppBuild,
		monitor.BuildSize{Format: string(body.Format), Download: body.Download, Install: body.Install, Categories: parts(body.Categories), Files: parts(body.Files)})
	if s.artifactError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusOK, BuildSizeSaved{Download: body.Download, Install: body.Install})
}
