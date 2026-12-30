package delivery

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/domain/delivery"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/ratelimit"
)

// maxEventsBody is the batch size limit (ADR-0017 §1).
const maxEventsBody = 64 << 10

// RecordEvents stores a batch of device events.
func (s server) RecordEvents(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var body EventBatch
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxEventsBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		if errors.As(err, new(*http.MaxBytesError)) {
			httpx.WriteProblem(w, r, http.StatusRequestEntityTooLarge, "too_large", "The batch is over 64 KiB.")
			return
		}
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", "The body must be an EventBatch (protocol 1) with no unknown fields.")
		return
	}
	batch, ok := toBatch(body)
	if !ok {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", "The body must be an EventBatch (protocol 1) with no unknown fields.")
		return
	}
	if s.checks == nil {
		httpx.WriteProblem(w, r, http.StatusServiceUnavailable, "temporarily_unavailable", "Keep the events and retry later.")
		return
	}
	d, err := s.limits.Allow(r.Context(), EventsInstallationLimit, body.AppId.String()+":"+body.InstallationId)
	if err != nil {
		httpx.WriteProblem(w, r, http.StatusServiceUnavailable, "temporarily_unavailable", "Keep the events and retry later.")
		return
	}
	if !d.Allowed {
		w.Header().Set("Retry-After", strconv.Itoa(int(d.RetryAfter.Round(time.Second).Seconds())))
		httpx.WriteProblem(w, r, http.StatusTooManyRequests, "rate_limited", "Too many batches from this installation; retry later.")
		return
	}
	if addr, err := netip.ParseAddr(ratelimit.ClientIP(r, s.trusted)); err == nil && s.countries != nil {
		batch.Country = s.countries.Country(addr)
	}
	n, err := s.checks.Record(r.Context(), batch)
	if err != nil {
		s.Health.Log.ErrorContext(r.Context(), "recording events failed", "error", err)
		httpx.WriteProblem(w, r, http.StatusServiceUnavailable, "temporarily_unavailable", "Keep the events and retry later.")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(EventsAccepted{Accepted: int(n)})
}

// toBatch applies the contract's limits the JSON decoder can't and maps the batch to the domain.
func toBatch(b EventBatch) (delivery.Batch, bool) {
	if b.Protocol != 1 || !b.Platform.Valid() {
		return delivery.Batch{}, false
	}
	if !channelPattern.MatchString(b.Channel) || !installationPattern.MatchString(b.InstallationId) {
		return delivery.Batch{}, false
	}
	if len(b.Events) == 0 || len(b.Events) > delivery.MaxBatchEvents {
		return delivery.Batch{}, false
	}
	if (b.OsVersion != nil && !osVersionPattern.MatchString(*b.OsVersion)) || (b.SdkVersion != nil && !sdkVersionPattern.MatchString(*b.SdkVersion)) ||
		(b.AppVersion != nil && !versionPattern.MatchString(*b.AppVersion)) {
		return delivery.Batch{}, false
	}
	out := delivery.Batch{
		OrgID: b.OrganizationId, AppID: b.AppId, Platform: string(b.Platform), Channel: b.Channel,
		InstallationID: b.InstallationId, Events: make([]delivery.Event, 0, len(b.Events)),
	}
	if b.RuntimeId != nil {
		if *b.RuntimeId == uuid.Nil {
			return delivery.Batch{}, false
		}
		out.RuntimeID = *b.RuntimeId
	}
	if b.AppVersion != nil {
		out.AppVersion = *b.AppVersion
	}
	if b.OsVersion != nil {
		out.OSVersion = *b.OsVersion
	}
	if b.SdkVersion != nil {
		out.SDKVersion = *b.SdkVersion
	}
	for _, e := range b.Events {
		if e.Time < 0 {
			return delivery.Batch{}, false
		}
		ev := delivery.Event{ID: e.Id, Type: string(e.Type), Time: time.Unix(e.Time, 0).UTC()}
		if e.UpdateId != nil {
			ev.UpdateID = uuid.UUID(*e.UpdateId)
		}
		if e.Error != nil {
			ev.Error = string(*e.Error)
		}
		if !delivery.ValidEvent(ev) || (out.RuntimeID == uuid.Nil && (ev.Type != "session_start" || ev.UpdateID != uuid.Nil)) {
			return delivery.Batch{}, false
		}
		out.Events = append(out.Events, ev)
	}
	return out, true
}
