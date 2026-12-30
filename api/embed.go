// Package api embeds the OpenAPI documents so each binary serves its own
// contract, exactly as written, at /openapi.yaml and as Swagger UI at /docs.
package api

import _ "embed"

// Customer is api/customer.v1.yaml.
//
//go:embed customer.v1.yaml
var Customer []byte

// Admin is api/admin.v1.yaml.
//
//go:embed admin.v1.yaml
var Admin []byte

// Delivery is api/delivery.v1.yaml.
//
//go:embed delivery.v1.yaml
var Delivery []byte

// Ingest is api/ingest.v1.yaml.
//
//go:embed ingest.v1.yaml
var Ingest []byte
