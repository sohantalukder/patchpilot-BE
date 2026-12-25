package customer

import (
	"encoding/json"
	"errors"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	"github.com/sohantalukder/patchpilot/internal/fingerprint"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

// GetToken describes the presented API token (CLI login and doctor).
func (s server) GetToken(w http.ResponseWriter, r *http.Request) {
	p, err := s.orgs.AuthenticateAPIToken(r.Context(), bearer(r))
	if err != nil {
		s.tokenError(w, r, err)
		return
	}
	info := TokenInfo{TokenId: p.TokenID, OrganizationId: p.OrgID, Scopes: []TokenInfoScopes{}}
	for _, sc := range p.Scopes {
		info.Scopes = append(info.Scopes, TokenInfoScopes(sc))
	}
	writeJSON(w, http.StatusOK, info)
}

// ListApps lists the token organization's apps (apps:read).
func (s server) ListApps(w http.ResponseWriter, r *http.Request) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	apps, err := s.orgs.ListApps(r.Context(), tenancy.TokenActor(p), p.OrgID)
	if err != nil {
		s.tokenError(w, r, err)
		return
	}
	out := AppList{Apps: []App{}}
	for _, a := range apps {
		out.Apps = append(out.Apps, appJSON(a))
	}
	writeJSON(w, http.StatusOK, out)
}

// GetApp returns one app with its platforms and channels (apps:read).
func (s server) GetApp(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	a, err := s.orgs.GetApp(r.Context(), tenancy.TokenActor(p), p.OrgID, appID)
	if err != nil {
		s.tokenError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, appJSON(a))
}

// ListRuntimes lists an app's runtimes (apps:read).
func (s server) ListRuntimes(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	runtimes, err := s.orgs.ListRuntimes(r.Context(), tenancy.TokenActor(p), p.OrgID, appID)
	if err != nil {
		s.tokenError(w, r, err)
		return
	}
	out := RuntimeList{Runtimes: []Runtime{}}
	for _, rt := range runtimes {
		out.Runtimes = append(out.Runtimes, Runtime{
			Id: rt.ID, Platform: Platform(rt.Platform), Fingerprint: rt.Fingerprint, FrameworkVersion: rt.FrameworkVersion,
			EngineVersion: rt.EngineVersion, BuildVariant: rt.BuildVariant, CreateTime: utc(rt.CreatedAt), ReleaseCount: rt.ReleaseCount,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// ListReleases lists an app's releases (apps:read).
func (s server) ListReleases(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	releases, err := s.orgs.ListReleases(r.Context(), tenancy.TokenActor(p), p.OrgID, appID)
	if err != nil {
		s.tokenError(w, r, err)
		return
	}
	out := ReleaseList{Releases: []Release{}}
	for _, rel := range releases {
		out.Releases = append(out.Releases, releaseJSON(rel))
	}
	writeJSON(w, http.StatusOK, out)
}

// RegisterRelease registers a store build and its runtime (releases:write).
func (s server) RegisterRelease(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	var body RegisterReleaseRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", "The body must be a RegisterReleaseRequest JSON object with no unknown fields.")
		return
	}
	reg, err := s.orgs.RegisterRelease(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, tenancy.NewRelease{
		Platform: string(body.Platform), Version: body.Version, Build: body.Build, Runtime: runtimeInputs(body.Runtime),
	})
	switch {
	case errors.Is(err, tenancy.ErrInvalidArgument):
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", err.Error())
	case errors.Is(err, tenancy.ErrAlreadyExists):
		httpx.WriteProblem(w, r, http.StatusConflict, "already_exists", err.Error())
	case err != nil:
		s.tokenError(w, r, err)
	default:
		writeJSON(w, http.StatusCreated, RegisteredRelease{Release: releaseJSON(reg.Release), NewRuntime: reg.NewRuntime})
	}
}

// RegisterRuntime registers a runtime at build time (releases:write, ADR-0016).
func (s server) RegisterRuntime(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	var in RuntimeInputs
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", "The body must be a RuntimeInputs JSON object with no unknown fields.")
		return
	}
	rt, created, err := s.orgs.RegisterRuntime(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, runtimeInputs(in))
	switch {
	case errors.Is(err, tenancy.ErrInvalidArgument):
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", err.Error())
	case err != nil:
		s.tokenError(w, r, err)
	default:
		status := http.StatusOK
		if created {
			status = http.StatusCreated
		}
		writeJSON(w, status, RegisteredRuntime{NewRuntime: created, Runtime: Runtime{
			Id: rt.ID, Platform: Platform(rt.Platform), Fingerprint: rt.Fingerprint, FrameworkVersion: rt.FrameworkVersion,
			EngineVersion: rt.EngineVersion, BuildVariant: rt.BuildVariant, CreateTime: utc(rt.CreatedAt), ReleaseCount: rt.ReleaseCount,
		}})
	}
}

// runtimeInputs maps the contract's runtime inputs to the fingerprint package's.
func runtimeInputs(in RuntimeInputs) fingerprint.Inputs {
	return fingerprint.Inputs{
		Schema: int(in.Schema), SDKProtocol: int(in.SdkProtocol), Platform: string(in.Platform), BuildVariant: in.BuildVariant,
		Framework: in.Framework, FrameworkVersion: in.FrameworkVersion, Engine: in.Engine, EngineVersion: in.EngineVersion,
		NewArchitecture: in.NewArchitecture, NativeModules: in.NativeModules, NativeLockDigest: in.NativeLockDigest,
		NativeSourceDigest: in.NativeSourceDigest, ABIs: in.Abis,
	}
}

// token authenticates the request's API token, answering the request itself on failure.
func (s server) token(w http.ResponseWriter, r *http.Request) (tenancy.TokenPrincipal, bool) {
	p, err := s.orgs.AuthenticateAPIToken(r.Context(), bearer(r))
	if err != nil {
		s.tokenError(w, r, err)
		return p, false
	}
	return p, true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
