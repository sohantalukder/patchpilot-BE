package delivery

import (
	"encoding/json"
	"net/http"

	"github.com/sohantalukder/patchpilot/internal/domain/delivery"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

// CheckForStoreUpdate answers an app's store update check (ADR-0031). It is
// rate limited per client address before the body is read (Mount); the
// request carries no installation ID to limit on.
func (s server) CheckForStoreUpdate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var body StoreCheckRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil || body.Protocol != 1 || (body.Platform != Android && body.Platform != Ios) ||
		!versionPattern.MatchString(body.InstalledVersion) {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", "The body must be a StoreCheckRequest (protocol 1) with no unknown fields.")
		return
	}
	unknown := StoreCheckResponse{Status: StoreCheckResponseStatusUnknown}
	if s.checks == nil {
		writeStore(w, http.StatusServiceUnavailable, unknown)
		return
	}
	a, err := s.checks.CheckStore(r.Context(), delivery.StoreRequest{OrgID: body.OrganizationId, AppID: body.AppId,
		Platform: string(body.Platform), InstalledVersion: body.InstalledVersion})
	if err != nil {
		s.Health.Log.ErrorContext(r.Context(), "store check failed", "error", err)
		writeStore(w, http.StatusServiceUnavailable, unknown)
		return
	}
	out := StoreCheckResponse{Status: StoreCheckResponseStatus(a.Status)}
	if a.LatestVersion != "" {
		out.LatestVersion = &a.LatestVersion
	}
	if a.Priority != nil {
		p := int(*a.Priority)
		out.Priority = &p
	}
	writeStore(w, http.StatusOK, out)
}

func writeStore(w http.ResponseWriter, status int, v StoreCheckResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
