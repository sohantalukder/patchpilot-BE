// Package rpcx is the Connect RPC baseline for the dashboard-facing APIs
// (ADR-0010, ADR-0018): shared handler options, the response model, and a
// guard that admits only the Connect protocol over POST.
package rpcx

import (
	"mime"
	"net/http"
	"strings"

	"connectrpc.com/connect"
	"github.com/go-chi/chi/v5"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"

	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

// HandlerOptions caps message size like REST bodies, requires the
// Connect-Protocol-Version header (which a plain cross-site form cannot send)
// and applies the response model (ADR-0018). Its interceptor runs outermost.
func HandlerOptions() []connect.HandlerOption {
	return []connect.HandlerOption{
		connect.WithReadMaxBytes(httpx.DefaultBodyLimit),
		connect.WithRequireConnectProtocolHeader(),
		connect.WithInterceptors(envelope()),
	}
}

// Mount registers each method of a generated Connect handler at its exact
// path, behind the protocol guard. Unknown methods fall through to the
// router's 404 problem. path is the service path the generated constructor
// returns, e.g. /customer.v1.Apps/.
func Mount(r chi.Router, path string, h http.Handler) {
	name := protoreflect.FullName(strings.Trim(path, "/"))
	d, err := protoregistry.GlobalFiles.FindDescriptorByName(name)
	sd, ok := d.(protoreflect.ServiceDescriptor)
	if err != nil || !ok {
		panic("rpcx: no service descriptor for " + path)
	}
	g := guard(h)
	for i := range sd.Methods().Len() {
		r.Handle(path+string(sd.Methods().Get(i).Name()), g)
	}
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
