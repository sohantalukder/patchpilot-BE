package httpx

import (
	"html"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOpenAPIDocumentServedVerbatim(t *testing.T) {
	spec := []byte("openapi: 3.1.0\ninfo:\n  title: x\n")
	rec := httptest.NewRecorder()
	Docs{Spec: spec}.GetOpenApiDocument(rec, httptest.NewRequest(http.MethodGet, "/openapi.yaml", nil))
	if rec.Code != http.StatusOK || rec.Body.String() != string(spec) || rec.Header().Get("Content-Type") != "application/yaml" {
		t.Fatalf("got %d %q %q", rec.Code, rec.Header().Get("Content-Type"), rec.Body)
	}
}

func TestDocsPagePinsAssetsWithIntegrity(t *testing.T) {
	rec := httptest.NewRecorder()
	Docs{Title: "API"}.GetApiDocs(rec, httptest.NewRequest(http.MethodGet, "/docs", nil))
	// html/template writes "+" in attributes as "&#43;"; browsers decode it
	// before checking integrity, so compare what the browser sees.
	body := html.UnescapeString(rec.Body.String())
	for _, want := range []string{
		`src="` + swaggerUIBundleURL + `" integrity="` + swaggerUIBundleSRI + `"`,
		`href="` + swaggerUICSSURL + `" integrity="` + swaggerUICSSSRI + `"`,
		"@" + swaggerUIVersion + "/",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("docs page missing %q", want)
		}
	}
}

func TestDocsPageCSPAllowsOnlyItsOwnInlineScript(t *testing.T) {
	rec := httptest.NewRecorder()
	Docs{Title: "API"}.GetApiDocs(rec, httptest.NewRequest(http.MethodGet, "/docs", nil))
	csp := rec.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, cspHash(swaggerInit)) || strings.Contains(csp, "script-src 'unsafe-inline'") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("csp = %q", csp)
	}
	if !strings.Contains(rec.Body.String(), "<script>"+swaggerInit+"</script>") {
		t.Fatal("inline script differs from the hashed one, so the browser would block it")
	}
}

func TestDocsPageEscapesTitle(t *testing.T) {
	rec := httptest.NewRecorder()
	Docs{Title: `</title><script>alert(1)</script>`}.GetApiDocs(rec, httptest.NewRequest(http.MethodGet, "/docs", nil))
	if strings.Contains(rec.Body.String(), "<script>alert(1)") {
		t.Fatal("title is not HTML-escaped")
	}
}
