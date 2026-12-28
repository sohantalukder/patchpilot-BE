package customer

import (
	"errors"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

// GetUpdateHealth returns an update's daily funnel (apps:read, ADR-0034), as GetUpdateHealth RPC does.
func (s server) GetUpdateHealth(w http.ResponseWriter, r *http.Request, appID, updateID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	hl, err := s.orgs.GetUpdateHealth(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, updateID)
	if s.artifactError(w, r, err) {
		return
	}
	out := UpdateHealth{Points: []HealthPoint{}, MinSample: tenancy.MinHealthSample, RetainedDays: hl.RetainedDays}
	if !hl.ComputedAt.IsZero() {
		t := utc(hl.ComputedAt)
		out.ComputeTime = &t
	}
	for _, pt := range hl.Points {
		out.Points = append(out.Points, HealthPoint{Day: openapi_types.Date{Time: pt.Day}, Platform: Platform(pt.Platform),
			Downloaded: pt.Downloaded, DownloadFailed: pt.DownloadFailed, Started: pt.Started, Healthy: pt.Healthy, RolledBack: pt.RolledBack})
	}
	writeJSON(w, r, http.StatusOK, out)
}

// GetUpdateProblems returns an update's problem counts and the most recently
// seen problem installations (apps:read, ADR-0034), as the Analytics RPCs do.
func (s server) GetUpdateProblems(w http.ResponseWriter, r *http.Request, appID, updateID openapi_types.UUID, params GetUpdateProblemsParams) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	actor := tenancy.TokenActor(p)
	counts, days, err := s.orgs.GetUpdateProblems(r.Context(), actor, p.OrgID, appID, updateID)
	if s.artifactError(w, r, err) {
		return
	}
	f := tenancy.ProblemFilter{}
	if params.Problem != nil {
		f.Problem = *params.Problem
	}
	devices, _, _, err := s.orgs.ListProblemDevices(r.Context(), actor, p.OrgID, appID, updateID, f, restPage)
	if errors.Is(err, tenancy.ErrInvalidArgument) {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	if s.artifactError(w, r, err) {
		return
	}
	out := UpdateProblems{Counts: []ProblemCount{}, Devices: []ProblemDevice{}, WindowDays: days}
	for _, c := range counts {
		out.Counts = append(out.Counts, ProblemCount{Problem: c.Problem, Installations: c.Installations})
	}
	for _, d := range devices {
		pd := ProblemDevice{InstallationId: d.InstallationID, Platform: Platform(d.Platform), RuntimeId: d.RuntimeID, Channel: d.Channel,
			Problem: d.Problem, Tries: d.Tries, FirstSeen: utc(d.FirstSeen), LastSeen: utc(d.LastSeen)}
		if d.OSVersion != "" {
			pd.OsVersion = &d.OSVersion
		}
		if d.SDKVersion != "" {
			pd.SdkVersion = &d.SDKVersion
		}
		out.Devices = append(out.Devices, pd)
	}
	writeJSON(w, r, http.StatusOK, out)
}
