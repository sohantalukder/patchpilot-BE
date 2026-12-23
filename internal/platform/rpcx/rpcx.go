// Package rpcx is the Connect RPC baseline for the dashboard-facing APIs
// (ADR-0010): shared handler options and a guard that admits only the Connect
// protocol over POST.
package rpcx

import (
	"mime"
	"net/http"

	"connectrpc.com/connect"
	"github.com/go-chi/chi/v5"

	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

// HandlerOptions caps message size like REST bodies and requires the
// Connect-Protocol-Version header, which a plain cross-site form cannot send.
func HandlerOptions() []connect.HandlerOption {
	return []connect.HandlerOption{
		connect.WithReadMaxBytes(httpx.DefaultBodyLimit),
		connect.WithRequireConnectProtocolHeader(),
	}
}

// Mount registers a generated Connect handler under its service path, behind
// the protocol guard. The baseline router middleware still applies.
func Mount(r chi.Router, path string, h http.Handler) {
	r.Handle(path+"*", guard(h))
}

// connectContentTypes are the unary Connect protocol encodings. gRPC and
// gRPC-Web content types are refused.
var connectContentTypes = map[string]bool{"application/json": true, "application/proto": true}

func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			httpx.WriteProblem(w, r, http.StatusMethodNotAllowed, "method_not_allowed", "")
			return
		}
		mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || !connectContentTypes[mt] {
			httpx.WriteProblem(w, r, http.StatusUnsupportedMediaType, "unsupported_protocol", "Only the Connect protocol is accepted.")
			return
		}
		next.ServeHTTP(w, r)
	})
}
