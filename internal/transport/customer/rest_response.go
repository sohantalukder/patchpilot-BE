package customer

import (
	"encoding/json"
	"net/http"

	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
	"github.com/sohantalukder/patchpilot/internal/platform/paging"
)

// writeJSON writes a success in the response model (ADR-0018):
// {"data": v, "meta": {"requestId": ...}} with the given status. Errors go
// through httpx.WriteProblem instead.
func writeJSON(w http.ResponseWriter, r *http.Request, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(responseEnvelope{Data: v, Meta: Meta{RequestId: httpx.RequestID(r.Context())}})
}

// responseEnvelope is every 2xx JSON body on this API.
type responseEnvelope struct {
	Data any  `json:"data"`
	Meta Meta `json:"meta"`
}

// restPage is the page a REST list returns: the first 200 rows, the most one
// console page holds.
// shortcut: CLI lists see the first 200 rows only; add REST paging when a CLI user needs more.
var restPage = paging.Request{Size: 200}
