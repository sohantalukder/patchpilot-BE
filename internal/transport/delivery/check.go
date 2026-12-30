package delivery

import (
	"encoding/json"
	"net/http"
	"net/netip"
	"strconv"
	"time"

	"github.com/sohantalukder/patchpilot/internal/domain/delivery"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/ratelimit"
)

// server implements the generated ServerInterface.
type server struct {
	httpx.Handlers
	checks    *delivery.Service
	limits    ratelimit.Checker
	trusted   []netip.Prefix
	countries CountryLookup
}

var _ ServerInterface = server{}

// CheckForUpdate answers a device's update check.
func (s server) CheckForUpdate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var body CheckRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil || !validCheck(body) {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", "The body must be a CheckRequest (protocol 1) with no unknown fields.")
		return
	}
	if s.checks == nil {
		writeAnswer(w, http.StatusServiceUnavailable, CheckResponse{Status: CheckResponseStatusTemporarilyUnavailable})
		return
	}
	d, err := s.limits.Allow(r.Context(), InstallationLimit, body.AppId.String()+":"+body.InstallationId)
	if err != nil {
		writeAnswer(w, http.StatusServiceUnavailable, CheckResponse{Status: CheckResponseStatusTemporarilyUnavailable})
		return
	}
	if !d.Allowed {
		w.Header().Set("Retry-After", strconv.Itoa(int(d.RetryAfter.Round(time.Second).Seconds())))
		httpx.WriteProblem(w, r, http.StatusTooManyRequests, "rate_limited", "Too many checks from this installation; retry later.")
		return
	}
	a, err := s.checks.Check(r.Context(), delivery.Request{
		OrgID: body.OrganizationId, AppID: body.AppId, RuntimeID: body.RuntimeId, Platform: string(body.Platform), Channel: body.Channel,
		InstallationID: body.InstallationId, Generation: body.Generation, RootVersion: body.RootVersion,
	})
	if err != nil {
		s.Health.Log.ErrorContext(r.Context(), "update check failed", "error", err)
		writeAnswer(w, http.StatusServiceUnavailable, CheckResponse{Status: CheckResponseStatusTemporarilyUnavailable})
		return
	}
	out := CheckResponse{Status: CheckResponseStatus(a.Status), Deployment: envelope(a.Deployment), Content: envelope(a.Content)}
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
		out.Downloads = &dl
	}
	writeAnswer(w, http.StatusOK, out)
}

// validCheck applies the contract's limits the JSON decoder can't.
func validCheck(b CheckRequest) bool {
	if b.Protocol != 1 || (b.Platform != Android && b.Platform != Ios) || b.Generation < 0 || b.RootVersion < 0 {
		return false
	}
	if !channelPattern.MatchString(b.Channel) || !installationPattern.MatchString(b.InstallationId) {
		return false
	}
	return true
}

func envelope(raw []byte) *CheckEnvelope {
	var e CheckEnvelope
	if len(raw) == 0 || json.Unmarshal(raw, &e) != nil {
		return nil
	}
	return &e
}

func writeAnswer(w http.ResponseWriter, status int, v CheckResponse) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
