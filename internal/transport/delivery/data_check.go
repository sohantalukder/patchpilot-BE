package delivery

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/sohantalukder/patchpilot/internal/domain/delivery"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/signing"
)

// CheckForData answers a device's data check (ADR-0028 §7) with the same
// limits and failure handling as CheckForUpdate.
func (s server) CheckForData(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	unavailable := DataCheckResponse{Status: DataCheckResponseStatusTemporarilyUnavailable}
	var body DataCheckRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil || !validDataCheck(body) {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", "The body must be a DataCheckRequest (protocol 1) with no unknown fields.")
		return
	}
	if s.checks == nil {
		writeData(w, http.StatusServiceUnavailable, unavailable)
		return
	}
	d, err := s.limits.Allow(r.Context(), InstallationLimit, body.AppId.String()+":"+body.InstallationId)
	if err != nil {
		writeData(w, http.StatusServiceUnavailable, unavailable)
		return
	}
	if !d.Allowed {
		w.Header().Set("Retry-After", strconv.Itoa(int(d.RetryAfter.Round(time.Second).Seconds())))
		httpx.WriteProblem(w, r, http.StatusTooManyRequests, "rate_limited", "Too many checks from this installation; retry later.")
		return
	}
	a, err := s.checks.CheckData(r.Context(), delivery.DataRequest{
		OrgID: body.OrganizationId, AppID: body.AppId, Platform: string(body.Platform), Channel: body.Channel,
		Schema:         signing.SchemaRef{Name: body.Schema.Name, Major: body.Schema.Major},
		InstallationID: body.InstallationId, Generation: body.Generation, RootVersion: body.RootVersion,
	})
	if err != nil {
		s.Health.Log.ErrorContext(r.Context(), "data check failed", "error", err)
		writeData(w, http.StatusServiceUnavailable, unavailable)
		return
	}
	out := DataCheckResponse{Status: DataCheckResponseStatus(a.Status), Deployment: envelope(a.Deployment), Data: envelope(a.Content)}
	if len(a.Roots) > 0 {
		roots := []CheckEnvelope{}
		for _, raw := range a.Roots {
			if e := envelope(raw); e != nil {
				roots = append(roots, *e)
			}
		}
		out.Roots = &roots
	}
	if len(a.Downloads) > 0 {
		dl := []Download{}
		for _, x := range a.Downloads {
			dl = append(dl, Download{Path: x.Path, Url: x.URL, Sha256: x.SHA256, SizeBytes: x.SizeBytes, ExpireTime: x.ExpiresAt.UTC().Truncate(time.Second)})
		}
		out.Resources = &dl
	}
	writeData(w, http.StatusOK, out)
}

// validDataCheck applies the contract's limits the JSON decoder can't.
func validDataCheck(b DataCheckRequest) bool {
	return b.Protocol == 1 && (b.Platform == Android || b.Platform == Ios) && b.Generation >= 0 && b.RootVersion >= 0 &&
		channelPattern.MatchString(b.Channel) && installationPattern.MatchString(b.InstallationId) &&
		signing.SchemaRef{Name: b.Schema.Name, Major: b.Schema.Major}.Valid()
}

func writeData(w http.ResponseWriter, status int, v DataCheckResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
