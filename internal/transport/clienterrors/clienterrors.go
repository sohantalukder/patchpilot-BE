// Package clienterrors receives error reports from the PatchPilot web apps
// and keeps them in ops.crashes (ADR-0022 §6). Customer and staff APIs both
// serve it at POST /v1/client-errors.
package clienterrors

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/opslog"
	"github.com/sohantalukder/patchpilot/internal/platform/ratelimit"
)

// MaxReport bounds one report.
const MaxReport = 32 << 10

// Limit is the per-client-address rule for reports.
var Limit = ratelimit.Rule{Name: "client_errors", Limit: 30, Window: time.Minute}

// services names where a report came from in ops.crashes.
var services = map[string]string{"customer": "customer-web", "admin": "admin-web", "web": "site"}

type report struct {
	App       string `json:"app"`
	Source    string `json:"source"`
	Message   string `json:"message"`
	Stack     string `json:"stack"`
	URL       string `json:"url"`
	Release   string `json:"release"`
	RequestID string `json:"requestId"`
}

// Handle keeps one report. A browser request must carry origin as its Origin;
// server-side forwarders (the public site's route, Next instrumentation)
// send none.
func Handle(w http.ResponseWriter, r *http.Request, sink *opslog.Sink, origin string) {
	if o := r.Header.Get("Origin"); o != "" && o != origin {
		httpx.WriteProblem(w, r, http.StatusForbidden, "origin_not_allowed", "Reports are accepted from this app's own origin only.")
		return
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxReport))
	dec.DisallowUnknownFields()
	var rep report
	if err := dec.Decode(&rep); err != nil {
		detail := "The report isn't valid JSON for this endpoint."
		if mbe := new(http.MaxBytesError); errors.As(err, &mbe) {
			detail = "The report is over 32 KiB."
		}
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", detail)
		return
	}
	service, ok := services[rep.App]
	switch {
	case !ok:
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", "app must be customer, admin or web.")
		return
	case rep.Source != opslog.SourceBrowser && rep.Source != opslog.SourceNextServer:
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", "source must be browser or next-server.")
		return
	case strings.TrimSpace(rep.Message) == "" || !utf8.ValidString(rep.Message+rep.Stack+rep.URL):
		httpx.WriteProblem(w, r, http.StatusBadRequest, "invalid_body", "message is required and text must be UTF-8.")
		return
	}
	path, _, _ := strings.Cut(rep.URL, "?")
	sink.Crash(opslog.Crash{At: time.Now(), Source: rep.Source, Service: service, Message: opslog.Mask(rep.Message), Stack: opslog.Mask(rep.Stack),
		RequestID: rep.RequestID, URL: path, UserAgent: r.UserAgent(), Release: rep.Release})
	w.WriteHeader(http.StatusAccepted)
}
