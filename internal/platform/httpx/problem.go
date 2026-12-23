package httpx

import (
	"encoding/json"
	"net/http"
)

// Problem is an RFC 9457 problem details body.
type Problem struct {
	Type      string `json:"type"`
	Title     string `json:"title"`
	Status    int    `json:"status"`
	Code      string `json:"code"`
	Detail    string `json:"detail,omitempty"`
	RequestID string `json:"requestId,omitempty"`
}

// InvalidRequest answers a request whose parameters could not be parsed. It is
// the generated servers' ErrorHandlerFunc; the parse error is not echoed.
func InvalidRequest(w http.ResponseWriter, r *http.Request, _ error) {
	WriteProblem(w, r, http.StatusBadRequest, "invalid_request", "One or more request parameters are invalid.")
}

// WriteProblem writes a problem response. Detail must never carry internals.
func WriteProblem(w http.ResponseWriter, r *http.Request, status int, code, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(Problem{
		Type: "about:blank", Title: http.StatusText(status), Status: status,
		Code: code, Detail: detail, RequestID: RequestID(r.Context()),
	})
}
