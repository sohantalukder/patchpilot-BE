package customer

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/sohantalukder/patchpilot/internal/domain/tenancy"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/signing"
)

// PushRoot verifies and stores the app's next trust root (roots:write).
func (s server) PushRoot(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	body, ok := rawBody(w, r, signing.MaxRootEnvelope)
	if !ok {
		return
	}
	root, err := s.orgs.PushRoot(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, body)
	if s.signingError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusCreated, rootJSON(root))
}

// GetLatestRoot returns the app's newest trust root (apps:read).
func (s server) GetLatestRoot(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	root, err := s.orgs.LatestRoot(r.Context(), tenancy.TokenActor(p), p.OrgID, appID)
	if s.signingError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusOK, rootJSON(root))
}

// ValidateUpdate runs the draft checks without storing anything (updates:write).
func (s server) ValidateUpdate(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID) {
	s.draft(w, r, appID, true)
}

// DraftUpdate stores a draft with its server-built manifest (updates:write).
func (s server) DraftUpdate(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID) {
	s.draft(w, r, appID, false)
}

func (s server) draft(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID, dryRun bool) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	var body DraftUpdateRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", "The body must be a DraftUpdateRequest JSON object with no unknown fields.")
		return
	}
	in := tenancy.NewUpdate{Platform: string(body.Platform), RuntimeID: body.RuntimeId, Format: string(body.Format)}
	if body.DataSchemaFrom != nil {
		in.DataSchemaFrom = *body.DataSchemaFrom
	}
	if body.DataSchemaTo != nil {
		in.DataSchemaTo = *body.DataSchemaTo
	}
	for _, f := range body.Files {
		in.Files = append(in.Files, tenancy.UpdateFile{Path: f.Path, ArtifactID: f.ArtifactId})
	}
	u, err := s.orgs.DraftUpdate(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, in, dryRun)
	if s.signingError(w, r, err) {
		return
	}
	if dryRun {
		entry := ""
		for _, f := range u.Files {
			if f.Kind == "hermes_bundle" {
				entry = f.Path
			}
		}
		writeJSON(w, r, http.StatusOK, UpdateValidation{Entry: entry, ArtifactCount: u.ArtifactCount})
		return
	}
	writeJSON(w, r, http.StatusCreated, updateJSON(u))
}

// ListUpdates lists an app's updates (apps:read).
func (s server) ListUpdates(w http.ResponseWriter, r *http.Request, appID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	list, _, err := s.orgs.ListUpdates(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, restPage)
	if s.signingError(w, r, err) {
		return
	}
	out := UpdateList{Updates: []Update{}}
	for _, u := range list {
		out.Updates = append(out.Updates, updateJSON(u))
	}
	writeJSON(w, r, http.StatusOK, out)
}

// GetUpdate returns an update with its files (apps:read).
func (s server) GetUpdate(w http.ResponseWriter, r *http.Request, appID, updateID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	u, err := s.orgs.GetUpdate(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, updateID)
	if s.signingError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusOK, updateJSON(u))
}

// SignUpdate accepts the signature of a draft (updates:write).
func (s server) SignUpdate(w http.ResponseWriter, r *http.Request, appID, updateID openapi_types.UUID) {
	p, ok := s.token(w, r)
	if !ok {
		return
	}
	body, ok := rawBody(w, r, signing.MaxContentEnvelope)
	if !ok {
		return
	}
	u, err := s.orgs.SignUpdate(r.Context(), tenancy.TokenActor(p), p.OrgID, appID, updateID, body)
	if s.signingError(w, r, err) {
		return
	}
	writeJSON(w, r, http.StatusOK, updateJSON(u))
}

// rawBody reads at most limit bytes: envelopes are stored exactly as sent.
func rawBody(w http.ResponseWriter, r *http.Request, limit int) ([]byte, bool) {
	b, err := io.ReadAll(io.LimitReader(r.Body, int64(limit)+1))
	if err != nil || len(b) > limit {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", "The body must be a DSSE envelope within the size limit.")
		return nil, false
	}
	return b, true
}

// signingError answers err if there is one and reports whether it did.
func (s server) signingError(w http.ResponseWriter, r *http.Request, err error) bool {
	if errors.Is(err, tenancy.ErrNoRoot) {
		httpx.WriteProblem(w, r, http.StatusConflict, "no_root", err.Error())
		return true
	}
	return s.artifactError(w, r, err)
}

func envelopeJSON(raw []byte) *Envelope {
	var e Envelope
	if len(raw) == 0 || json.Unmarshal(raw, &e) != nil {
		return nil
	}
	return &e
}

func rootJSON(r tenancy.RootInfo) TrustRoot {
	out := TrustRoot{Version: r.Version, ExpireTime: utc(r.ExpiresAt), CreateTime: utc(r.CreatedAt)}
	if e := envelopeJSON(r.Envelope); e != nil {
		out.Envelope = *e
	}
	return out
}

func updateJSON(u tenancy.Update) Update {
	out := Update{
		Id: u.ID, Platform: Platform(u.Platform), RuntimeId: u.RuntimeID, Format: UpdateFormat(u.Format), Status: UpdateStatus(u.Status),
		PayloadSha256: u.PayloadSHA256, ArtifactCount: u.ArtifactCount, CreatedBy: UpdateCreatedBy(u.CreatedBy), CreateTime: utc(u.CreatedAt),
		Envelope: envelopeJSON(u.Envelope),
	}
	if len(u.Payload) > 0 {
		p := base64.StdEncoding.EncodeToString(u.Payload)
		out.Payload = &p
	}
	if u.Status == "signed" {
		out.RootVersion, out.SignerKeyIds = &u.RootVersion, &u.SignerKeyIDs
	}
	if u.SignedAt != nil {
		t := utc(*u.SignedAt)
		out.SignTime = &t
	}
	if u.Files != nil {
		files := []UpdateFile{}
		for _, f := range u.Files {
			files = append(files, UpdateFile{Path: f.Path, ArtifactId: f.ArtifactID, Kind: ArtifactKind(f.Kind), Sha256: f.SHA256,
				SizeBytes: f.SizeBytes, Status: UpdateFileStatus(f.Status)})
		}
		out.Files = &files
	}
	return out
}
