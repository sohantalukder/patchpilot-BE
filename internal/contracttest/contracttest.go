// Package contracttest checks a surface's router against its OpenAPI contract:
// it must serve exactly the documented operations, and real responses must
// validate against the documented schemas.
package contracttest

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/legacy"
	"github.com/go-chi/chi/v5"

	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

// rpcRoutePrefix marks Connect RPC routes (ADR-0010). Their contract is the
// proto files, so they are excluded from the OpenAPI route comparison.
const rpcRoutePrefix = "/patchpilot."

type pinger struct{ err error }

func (p pinger) Ping(context.Context) error { return p.err }

// Mount registers the surface's generated routes, as its binary does.
type Mount func(r chi.Router, h httpx.Health)

// Check runs the contract checks. Every operation is exercised with healthy
// and failing dependencies so both success and error responses are validated.
//
// shortcut: only parameterless GET operations are exercised; extend with
// per-operation request fixtures when the first operation with parameters or
// a body lands (P2).
func Check(t *testing.T, spec *openapi3.T, mount Mount) {
	t.Helper()
	ctx := context.Background()
	if err := spec.Validate(ctx); err != nil {
		t.Fatalf("contract is invalid: %v", err)
	}
	specRouter, err := legacy.NewRouter(spec)
	if err != nil {
		t.Fatalf("build spec router: %v", err)
	}

	documented := map[string]bool{}
	for path, item := range spec.Paths.Map() {
		for method := range item.Operations() {
			documented[method+" "+path] = true
		}
	}

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, dep := range []pinger{{}, {err: errors.New("down")}} {
		r := httpx.NewRouter(log)
		mount(r, httpx.Health{Log: log, Ready: dep})

		served := map[string]bool{}
		_ = chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
			if !strings.HasPrefix(route, rpcRoutePrefix) {
				served[method+" "+route] = true
			}
			return nil
		})
		if a, b := keys(documented), keys(served); strings.Join(a, ",") != strings.Join(b, ",") {
			t.Fatalf("served routes %v differ from documented operations %v", b, a)
		}

		for op := range documented {
			method, path, _ := strings.Cut(op, " ")
			if method != http.MethodGet || strings.Contains(path, "{") {
				t.Fatalf("%s: contracttest cannot exercise this operation yet", op)
			}
			req := httptest.NewRequest(method, spec.Servers[0].URL+path, nil)
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			route, params, err := specRouter.FindRoute(req)
			if err != nil {
				t.Fatalf("%s: %v", op, err)
			}
			// JSON bodies are schema-validated; documents and HTML pages
			// (openapi.yaml, docs) are checked for status and content type only.
			contentType := rec.Header().Get("Content-Type")
			isJSON := strings.Contains(contentType, "json")
			in := &openapi3filter.ResponseValidationInput{
				RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route},
				Status:                 rec.Code,
				Header:                 rec.Header(),
				Options:                &openapi3filter.Options{IncludeResponseStatus: true, ExcludeResponseBody: !isJSON},
			}
			if !isJSON {
				ref := route.Operation.Responses.Status(rec.Code)
				if ref == nil || ref.Value.Content.Get(strings.TrimSpace(strings.Split(contentType, ";")[0])) == nil {
					t.Errorf("%s returned %d with undocumented content type %q", op, rec.Code, contentType)
				}
			}
			in.SetBodyBytes(rec.Body.Bytes())
			if err := openapi3filter.ValidateResponse(ctx, in); err != nil {
				t.Errorf("%s (dependency err=%v) returned %d %s: %v", op, dep.err, rec.Code, rec.Body, err)
			}
		}
	}
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
