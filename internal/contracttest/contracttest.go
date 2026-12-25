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
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/legacy"
	"github.com/go-chi/chi/v5"

	"github.com/sohantalukder/patchpilot/internal/platform/httpx"
)

// rpcRoute matches Connect RPC routes such as /customer.v1.Apps/ListApps
// (ADR-0010, ADR-0018). Their contract is the proto files, so they are
// excluded from the OpenAPI route comparison.
var rpcRoute = regexp.MustCompile(`^/[a-z]+\.v[0-9]+\.[A-Z][A-Za-z]*/`)

type pinger struct{ err error }

func (p pinger) Ping(context.Context) error { return p.err }

// Mount registers the surface's generated routes, as its binary does.
type Mount func(r chi.Router, h httpx.Health)

// Fixture builds the request that exercises one operation, given the
// contract's server URL. Fixtures are keyed "METHOD /path" as in the contract.
type Fixture func(serverURL string) *http.Request

// Check runs the contract checks. Every exercised operation runs with healthy
// and failing dependencies so both success and error responses are validated.
// Parameterless GET operations are exercised automatically; operations with
// parameters only when a fixture is given (their full behaviour needs real
// dependencies and is covered by integration tests). All operations are
// route-checked.
func Check(t *testing.T, spec *openapi3.T, mount Mount, fixtures map[string]Fixture) {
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
		r := httpx.NewRouter(log, nil)
		mount(r, httpx.Health{Log: log, Ready: dep})

		served := map[string]bool{}
		_ = chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
			if !rpcRoute.MatchString(route) {
				served[method+" "+route] = true
			}
			return nil
		})
		if a, b := keys(documented), keys(served); strings.Join(a, ",") != strings.Join(b, ",") {
			t.Fatalf("served routes %v differ from documented operations %v", b, a)
		}

		for op := range documented {
			method, path, _ := strings.Cut(op, " ")
			var req *http.Request
			switch fixture, ok := fixtures[op]; {
			case ok:
				req = fixture(spec.Servers[0].URL)
			case method == http.MethodGet && !strings.Contains(path, "{") && len(spec.Paths.Find(path).GetOperation(method).Parameters) == 0:
				req = httptest.NewRequest(method, spec.Servers[0].URL+path, nil)
			default:
				continue // route-checked above; behaviour covered by integration tests
			}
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
				bodyless := ref != nil && rec.Body.Len() == 0 && len(ref.Value.Content) == 0
				if !bodyless && (ref == nil || ref.Value.Content.Get(strings.TrimSpace(strings.Split(contentType, ";")[0])) == nil) {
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
