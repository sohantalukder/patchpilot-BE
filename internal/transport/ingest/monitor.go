package ingest

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/sohantalukder/patchpilot/internal/domain/monitor"
	"github.com/sohantalukder/patchpilot/internal/domain/monitor/intake"
	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/ratelimit"
)

type server struct {
	httpx.Handlers
	monitor *intake.Service
	keys    monitor.Keys
	limits  ratelimit.Checker
	records *prometheus.CounterVec
	// countries and trusted turn a batch's client address into a country (ADR-0051 §5).
	countries CountryLookup
	trusted   []netip.Prefix
}

var _ ServerInterface = server{}

// GetMonitorConfig answers a monitor SDK's config call.
func (s server) GetMonitorConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	body, ok := readBody(w, r, monitor.MaxConfigBody)
	if !ok {
		return
	}
	c, err := monitor.DecodeConfig(body)
	if err != nil {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", "The body must be a monitor-v1 config request.")
		return
	}
	if !s.allow(w, r, ConfigInstallLimit, c.App.String()+":"+c.Installation) {
		return
	}
	a, err := s.monitor.Config(r.Context(), c)
	if err != nil {
		s.unavailable(w, r, err)
		return
	}
	out := MonitorConfig{Protocols: monitor.Protocols, Monitoring: MonitoringState(a.Monitoring), LaunchCrashWaitMs: a.LaunchCrashWaitMs,
		ExpiresAt: a.ExpiresAt.UnixMilli()}
	out.Capture.Screenshot, out.Capture.Video, out.Capture.Taps = a.Capture.Screenshot, a.Capture.Video, a.Capture.Taps
	traces, replays, profiles := a.Capture.Traces, a.Capture.Replays, a.Capture.Profiles
	out.Capture.Traces, out.Capture.Replays, out.Capture.Profiles = &traces, &replays, &profiles
	if a.Token != "" {
		out.Token = &a.Token
	}
	writeJSON(w, http.StatusOK, out)
}

// DeleteMonitorData queues the deletion of an installation's stored records.
func (s server) DeleteMonitorData(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	body, ok := readBody(w, r, monitor.MaxConfigBody)
	if !ok {
		return
	}
	c, err := monitor.DecodeConfig(body)
	if err != nil {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", "The body must be a monitor-v1 delete request.")
		return
	}
	if !s.allow(w, r, ConfigInstallLimit, c.App.String()+":"+c.Installation) {
		return
	}
	switch err := s.monitor.Delete(r.Context(), c); {
	case errors.Is(err, intake.ErrNoToken):
		httpx.WriteProblem(w, r, http.StatusUnauthorized, "invalid_token", "Call config for a token, then retry.")
	case err != nil:
		s.unavailable(w, r, err)
	default:
		w.WriteHeader(http.StatusAccepted)
	}
}

// RecordMonitorRecords stores a batch of logs, errors and session records.
func (s server) RecordMonitorRecords(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	body, ok := readBody(w, r, monitor.MaxRecordsBody)
	if !ok {
		return
	}
	b, err := monitor.DecodeBatch(body, time.Now())
	if err != nil {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", "The body must be a monitor-v1 record batch.")
		return
	}
	if !s.allow(w, r, RecordsInstallLimit, b.App.String()+":"+b.Installation) {
		return
	}
	country := ""
	if addr, err := netip.ParseAddr(ratelimit.ClientIP(r, s.trusted)); err == nil && s.countries != nil {
		country = s.countries.Country(addr)
	}
	a, err := s.monitor.Records(r.Context(), b, country)
	if err != nil {
		s.unavailable(w, r, err)
		return
	}
	for result, n := range map[string]int{"accepted": a.Accepted, "duplicate": a.Duplicate, "invalid": a.Invalid, "refused": a.Refused} {
		s.records.WithLabelValues(result).Add(float64(n))
	}
	writeJSON(w, http.StatusAccepted, RecordsAnswer{Accepted: a.Accepted, Duplicate: a.Duplicate, Invalid: a.Invalid, Refused: a.Refused,
		Protocols: monitor.Protocols, Monitoring: MonitoringState(a.Monitoring)})
}

// UploadMonitorAttachment stores an error's screenshot, frames, OS report or attached file in the slot its record opened.
func (s server) UploadMonitorAttachment(w http.ResponseWriter, r *http.Request, id openapi_types.UUID) {
	w.Header().Set("Cache-Control", "no-store")
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	t, ok := s.keys.Parse(token, time.Now())
	if !ok {
		httpx.WriteProblem(w, r, http.StatusUnauthorized, "invalid_token", "Call config for a token, then retry.")
		return
	}
	if !s.allow(w, r, AttachmentInstallLimit, t.App.String()+":"+t.Installation) {
		return
	}
	kind, limit := monitor.KindScreenshot, int64(monitor.MaxAttachmentBody)
	ct, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";")
	switch strings.TrimSpace(ct) {
	case monitor.FramesType:
		kind, limit = monitor.KindFrames, monitor.MaxFramesBody
	case monitor.ANRType:
		kind, limit = monitor.KindANR, monitor.MaxReportBody
	case monitor.TombstoneType:
		kind, limit = monitor.KindTombstone, monitor.MaxReportBody
	case monitor.FileType:
		kind, limit = monitor.KindFile, monitor.MaxFileBytes
	case monitor.ReplayType:
		kind, limit = monitor.KindReplay, monitor.MaxFramesBody
	}
	body, ok := readBody(w, r, limit)
	if !ok {
		return
	}
	switch err := s.monitor.Attach(r.Context(), token, id, kind, body); {
	case errors.Is(err, intake.ErrNoToken):
		httpx.WriteProblem(w, r, http.StatusUnauthorized, "invalid_token", "Call config for a token, then retry.")
	case errors.Is(err, intake.ErrNotJPEG):
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", "The body must be a JPEG image, a frames bundle of JPEGs, or a non-empty OS report.")
	case errors.Is(err, intake.ErrNoSlot):
		httpx.WriteProblem(w, r, http.StatusNotFound, "no_slot", "No accepted error named this attachment, or it was already sent.")
	case errors.Is(err, intake.ErrAttachRefused):
		httpx.WriteProblem(w, r, http.StatusConflict, "refused", "Monitoring or this kind of capture is off for this app, or its attachment cap is spent.")
	case err != nil:
		s.unavailable(w, r, err)
	default:
		w.WriteHeader(http.StatusAccepted)
	}
}

// readBody reads at most limit bytes, answering 413 past it.
func readBody(w http.ResponseWriter, r *http.Request, limit int64) ([]byte, bool) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if errors.As(err, new(*http.MaxBytesError)) {
		httpx.WriteProblem(w, r, http.StatusRequestEntityTooLarge, "too_large", "The body is over this call's limit.")
		return nil, false
	}
	if err != nil {
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", "The body couldn't be read.")
		return nil, false
	}
	return body, true
}

// allow applies an installation's limit. Without a service (the contract test) it answers 503.
func (s server) allow(w http.ResponseWriter, r *http.Request, rule ratelimit.Rule, installation string) bool {
	if s.monitor == nil {
		httpx.WriteProblem(w, r, http.StatusServiceUnavailable, "temporarily_unavailable", "Keep the batch and retry later.")
		return false
	}
	d, err := s.limits.Allow(r.Context(), rule, s.keys.LimitKey(installation))
	if err != nil {
		s.unavailable(w, r, err)
		return false
	}
	if !d.Allowed {
		w.Header().Set("Retry-After", ratelimit.Seconds(d))
		httpx.WriteProblem(w, r, http.StatusTooManyRequests, "rate_limited", "Too many requests from this installation; retry later.")
		return false
	}
	return true
}

// unavailable logs err, which never holds record content, and answers 503.
func (s server) unavailable(w http.ResponseWriter, r *http.Request, err error) {
	s.Health.Log.ErrorContext(r.Context(), "monitor ingest failed", "error", err)
	httpx.WriteProblem(w, r, http.StatusServiceUnavailable, "temporarily_unavailable", "Keep the batch and retry later.")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
