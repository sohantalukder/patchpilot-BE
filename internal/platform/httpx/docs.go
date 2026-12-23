package httpx

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"html/template"
	"net/http"
)

// Swagger UI is loaded from a pinned CDN version with Subresource Integrity, so
// the browser refuses a tampered asset.
const (
	swaggerUIVersion   = "5.36.0"
	swaggerUICSSURL    = "https://cdn.jsdelivr.net/npm/swagger-ui-dist@" + swaggerUIVersion + "/swagger-ui.css"
	swaggerUICSSSRI    = "sha384-z/AtSaOHGn5MJ5auAHXUypohywlIWLBZo1jeGmhdpVIbCnFhxAH92cwdV41oyINc"
	swaggerUIBundleURL = "https://cdn.jsdelivr.net/npm/swagger-ui-dist@" + swaggerUIVersion + "/swagger-ui-bundle.js"
	swaggerUIBundleSRI = "sha384-fUpRgC19yPykTqzdrUbdAg8NTiu16NEKf9U12J+IJWCg8/1mEI8f2+PEIz60Wyd+"
)

// swaggerInit starts Swagger UI against this server's own document. The page
// CSP allows this exact inline script by hash, not with 'unsafe-inline'.
const swaggerInit = `window.ui = SwaggerUIBundle({ url: "./openapi.yaml", dom_id: "#swagger-ui", deepLinking: true });`

var (
	docsCSP = "default-src 'none'; " +
		"script-src https://cdn.jsdelivr.net " + cspHash(swaggerInit) + "; " +
		"style-src https://cdn.jsdelivr.net 'unsafe-inline'; " +
		"img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'"

	docsPage = template.Must(template.New("docs").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
<link rel="stylesheet" href="{{.CSS}}" integrity="{{.CSSSRI}}" crossorigin="anonymous">
</head>
<body>
<div id="swagger-ui"></div>
<script src="{{.Bundle}}" integrity="{{.BundleSRI}}" crossorigin="anonymous"></script>
<script>{{.Init}}</script>
</body>
</html>
`))
)

func cspHash(script string) string {
	sum := sha256.Sum256([]byte(script))
	return "'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
}

// Docs serves one REST surface's OpenAPI document and a Swagger UI page for it.
type Docs struct {
	Title string
	Spec  []byte
}

// GetOpenApiDocument serves the contract exactly as written in api/.
func (d Docs) GetOpenApiDocument(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/yaml")
	_, _ = w.Write(d.Spec)
}

// GetApiDocs serves Swagger UI for the contract.
func (d Docs) GetApiDocs(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer
	err := docsPage.Execute(&buf, map[string]any{
		"Title": d.Title, "CSS": swaggerUICSSURL, "CSSSRI": swaggerUICSSSRI,
		"Bundle": swaggerUIBundleURL, "BundleSRI": swaggerUIBundleSRI,
		"Init": template.JS(swaggerInit),
	})
	if err != nil {
		WriteProblem(w, r, http.StatusInternalServerError, "internal", "")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", docsCSP)
	_, _ = buf.WriteTo(w)
}
