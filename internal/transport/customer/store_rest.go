package customer

import (
	"net/http"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/sohantalukder/patchpilot/internal/domain/storerelease"
	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

// ListStoreReleases lists an app's store releases (store:read).
func (s server) ListStoreReleases(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	list, _, err := s.orgs.ListStoreReleases(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, restPage)
	if s.artifactError(w, r, err) {
		return
	}
	out := StoreReleaseList{Releases: []StoreRelease{}}
	for _, rel := range list {
		out.Releases = append(out.Releases, storeReleaseJSON(rel))
	}
	writeJSON(w, r, http.StatusOK, out)
}

// ReportStoreRelease records a store change the CLI made (store:write).
func (s server) ReportStoreRelease(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	var body ReportStoreReleaseRequest
	if !decodeStrict(w, r, &body, "ReportStoreReleaseRequest") {
		return
	}
	rel := storerelease.Release{Platform: string(body.Platform), Version: body.Version, Build: body.Build, StoreBuildID: deref(body.StoreBuildId),
		Track: body.Track, Status: string(body.Status), RolloutFraction: deref(body.RolloutFraction), ReviewState: deref(body.ReviewState),
		PhasedDay: body.PhasedDay}
	if body.PhasedState != nil {
		rel.PhasedState = string(*body.PhasedState)
	}
	if body.InAppUpdatePriority != nil {
		v := int64(*body.InAppUpdatePriority)
		rel.Priority = &v
	}
	out, err := s.orgs.ReportStoreRelease(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, string(body.Event), rel)
	if s.artifactError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusCreated, storeReleaseJSON(out))
}

// CheckStoreAction answers the CLI before a store change (store:write).
func (s server) CheckStoreAction(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	var body StoreActionInput
	if !decodeStrict(w, r, &body, "StoreActionInput") {
		return
	}
	decision, req, err := s.orgs.CheckStoreAction(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, actionOf(body))
	if s.artifactError(w, r, err) {
		return
	}
	out := StoreActionCheck{Decision: StoreActionCheckDecision(decision)}
	if req != nil {
		a := storeActionJSON(*req)
		out.Request = &a
	}
	writeJSON(w, r, http.StatusOK, out)
}

// GetStoreAction returns a store action request (store:read).
func (s server) GetStoreAction(w http.ResponseWriter, r *http.Request, appID, actionID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	a, err := s.orgs.GetStoreAction(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, actionID)
	if s.artifactError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusOK, storeActionJSON(a))
}

// ClaimStoreAction uses an approved request once (store:write).
func (s server) ClaimStoreAction(w http.ResponseWriter, r *http.Request, appID, actionID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	var body ClaimStoreActionRequest
	if !decodeStrict(w, r, &body, "ClaimStoreActionRequest") {
		return
	}
	a, err := s.orgs.ClaimStoreAction(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, actionID, body.ApprovalDigest)
	if s.artifactError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusOK, storeActionJSON(a))
}

// FinishStoreAction records how a claimed request went (store:write).
func (s server) FinishStoreAction(w http.ResponseWriter, r *http.Request, appID, actionID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	var body FinishStoreActionRequest
	if !decodeStrict(w, r, &body, "FinishStoreActionRequest") {
		return
	}
	if body.Outcome != FinishStoreActionRequestOutcomeSucceeded && body.Outcome != FinishStoreActionRequestOutcomeFailed {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", "outcome must be succeeded or failed.")
		return
	}
	a, err := s.orgs.FinishStoreAction(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, actionID,
		body.Outcome == FinishStoreActionRequestOutcomeSucceeded, deref(body.Message))
	if s.artifactError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusOK, storeActionJSON(a))
}

func actionOf(in StoreActionInput) storerelease.Action {
	a := storerelease.Action{Platform: string(in.Platform), Op: string(in.Op), Track: deref(in.Track), UserFraction: deref(in.UserFraction),
		Priority: in.InAppUpdatePriority, AppVersion: deref(in.AppVersion), Build: deref(in.Build), Phased: deref(in.Phased)}
	if in.VersionCodes != nil {
		a.VersionCodes = *in.VersionCodes
	}
	return a
}

func actionInputJSON(a storerelease.Action) StoreActionInput {
	out := StoreActionInput{Platform: Platform(a.Platform), Op: StoreActionInputOp(a.Op), Track: opt(a.Track), AppVersion: opt(a.AppVersion),
		Build: opt(a.Build), InAppUpdatePriority: a.Priority}
	if len(a.VersionCodes) > 0 {
		out.VersionCodes = &a.VersionCodes
	}
	if a.UserFraction != 0 {
		out.UserFraction = &a.UserFraction
	}
	if a.Phased {
		out.Phased = &a.Phased
	}
	return out
}

func storeActionJSON(a tenancy.StoreAction) StoreAction {
	out := StoreAction{Id: a.ID, Action: actionInputJSON(a.Action), CanonicalRequest: string(a.Request), ApprovalDigest: a.Digest,
		Production: a.Production, ApprovalRequired: a.ApprovalRequired, Runner: StoreActionRunner(a.Runner), State: StoreActionState(a.State),
		RequestedBy: StoreActionRequestedBy(a.RequestedBy), Result: opt(a.Result), ExpireTime: utc(a.ExpiresAt), CreateTime: utc(a.CreatedAt),
		DecideTime: optUTC(a.DecidedAt), StartTime: optUTC(a.StartedAt), FinishTime: optUTC(a.FinishedAt)}
	return out
}

func storeReleaseJSON(r tenancy.StoreRelease) StoreRelease {
	out := StoreRelease{Id: r.ID, Platform: Platform(r.Platform), Version: r.Version, Build: r.Build, StoreBuildId: opt(r.StoreBuildID),
		Track: r.Track, Status: StoreReleaseStatus(r.Status), ReviewState: opt(r.ReviewState), PhasedDay: r.PhasedDay,
		Source: StoreReleaseSource(r.Source), CreateTime: utc(r.CreatedAt), UpdateTime: utc(r.UpdatedAt)}
	if r.RolloutFraction != 0 {
		out.RolloutFraction = &r.RolloutFraction
	}
	if r.PhasedState != "" {
		ps := StoreReleasePhasedState(r.PhasedState)
		out.PhasedState = &ps
	}
	if r.Priority != nil {
		v := int(*r.Priority)
		out.InAppUpdatePriority = &v
	}
	return out
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

func opt(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func optUTC(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := utc(*t)
	return &u
}
