package customer

import (
	"encoding/base64"
	"encoding/json"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/signing"
)

// ListDeployments lists an app's deployments (apps:read).
func (s server) ListDeployments(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	list, _, err := s.orgs.ListDeployments(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, restPage)
	if s.signingError(w, r, err) {
		return
	}
	out := DeploymentList{Deployments: []Deployment{}}
	for _, d := range list {
		out.Deployments = append(out.Deployments, deploymentJSON(d))
	}
	writeJSON(w, r, http.StatusOK, out)
}

// CreateDeployment requests a deployment of a signed update (deployments:write).
func (s server) CreateDeployment(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	var body CreateDeploymentRequest
	if !decodeStrict(w, r, &body, "CreateDeploymentRequest") {
		return
	}
	in := tenancy.NewDeployment{Channel: body.Channel, MaxBasisPoints: body.MaxBasisPoints}
	if body.UpdateId != nil {
		in.UpdateID = *body.UpdateId
	}
	if body.RevisionNumber != nil {
		in.RevisionNumber = *body.RevisionNumber
	}
	d, err := s.orgs.CreateDeployment(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, in)
	if s.signingError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusCreated, deploymentJSON(d))
}

// GetDeployment returns a deployment with its steps (apps:read).
func (s server) GetDeployment(w http.ResponseWriter, r *http.Request, appID, deploymentID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	d, err := s.orgs.GetDeployment(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, deploymentID)
	if s.signingError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusOK, deploymentJSON(d))
}

// PrepareDeploymentStep builds the next document to sign (deployments:write).
func (s server) PrepareDeploymentStep(w http.ResponseWriter, r *http.Request, appID, deploymentID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	var body PrepareStepRequest
	if !decodeStrict(w, r, &body, "PrepareStepRequest") {
		return
	}
	bp := 0
	if body.BasisPoints != nil {
		bp = *body.BasisPoints
	}
	st, err := s.orgs.PrepareStep(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, deploymentID, string(body.Action), bp)
	if s.signingError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusCreated, stepJSON(st))
}

// PublishDeploymentStep publishes a prepared step with its signature (deployments:write).
func (s server) PublishDeploymentStep(w http.ResponseWriter, r *http.Request, appID, deploymentID, stepID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	body, ok := rawBody(w, r, signing.MaxDeploymentEnvelope)
	if !ok {
		return
	}
	st, err := s.orgs.PublishStep(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, deploymentID, stepID, body)
	if s.signingError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusOK, stepJSON(st))
}

// PauseDeployment stops offering a deployment to new installations (deployments:write).
func (s server) PauseDeployment(w http.ResponseWriter, r *http.Request, appID, deploymentID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	d, err := s.orgs.PauseDeployment(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, deploymentID)
	if s.signingError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusOK, deploymentJSON(d))
}

// ResumeDeployment offers a paused deployment again (deployments:write).
func (s server) ResumeDeployment(w http.ResponseWriter, r *http.Request, appID, deploymentID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	d, err := s.orgs.ResumeDeployment(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, deploymentID)
	if s.signingError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusOK, deploymentJSON(d))
}

// decodeStrict decodes a JSON body with no unknown fields, answering 400 itself on failure.
func decodeStrict(w http.ResponseWriter, r *http.Request, v any, name string) bool {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", "The body must be a "+name+" JSON object with no unknown fields.")
		return false
	}
	return true
}

func deploymentJSON(d tenancy.Deployment) Deployment {
	out := Deployment{
		Id: d.ID, Track: DeploymentTrack(d.Track), Platform: Platform(d.Platform), Channel: d.Channel, State: DeploymentState(d.State),
		MaxBasisPoints: d.MaxBasisPoints, CurrentBasisPoints: d.CurrentBasisPoints, LatestGeneration: d.LatestGeneration,
		ApprovalRequired: d.ApprovalRequired, RequestedBy: DeploymentRequestedBy(d.RequestedBy), CreateTime: utc(d.CreatedAt),
	}
	if d.Track == "data" {
		out.RevisionNumber, out.Schema = &d.RevisionNumber, &DataSchemaRef{Name: d.Schema.Name, Major: d.Schema.Major}
	} else {
		out.RuntimeId, out.UpdateId = &d.RuntimeID, &d.UpdateID
	}
	if d.ApprovalDigest != "" {
		out.ApprovalDigest = &d.ApprovalDigest
	}
	if d.ApprovalExpiresAt != nil {
		t := utc(*d.ApprovalExpiresAt)
		out.ApprovalExpireTime = &t
	}
	if d.Steps != nil {
		steps := []DeploymentStep{}
		for _, st := range d.Steps {
			steps = append(steps, stepJSON(st))
		}
		out.Steps = &steps
	}
	return out
}

func stepJSON(st tenancy.Step) DeploymentStep {
	out := DeploymentStep{
		Id: st.ID, Generation: st.Generation, Action: DeploymentStepAction(st.Action), BasisPoints: st.BasisPoints,
		Status: DeploymentStepStatus(st.Status), PayloadSha256: st.PayloadSHA256, ExpireTime: utc(st.ExpiresAt), CreateTime: utc(st.CreatedAt),
		Envelope: envelopeJSON(st.Envelope),
	}
	if st.Status == "prepared" {
		p := base64.StdEncoding.EncodeToString(st.Payload)
		out.Payload = &p
	}
	if st.Status == "published" {
		out.RootVersion, out.SignerKeyIds = &st.RootVersion, &st.SignerKeyIDs
	}
	if st.PublishedAt != nil {
		t := utc(*st.PublishedAt)
		out.PublishTime = &t
	}
	return out
}
