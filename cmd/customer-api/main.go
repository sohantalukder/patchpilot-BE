// Command customer-api: Customer API, REST for the CLI and CI, Connect RPC for the customer dashboard (ADR-0010).
package main

import (
	"github.com/sohantalukder/patchpilot/internal/platform/config"
	"github.com/sohantalukder/patchpilot/internal/platform/service"
	"github.com/sohantalukder/patchpilot/internal/transport/customer"
)

func main() {
	service.Main("customer-api", config.Spec{DefaultHTTPAddr: "127.0.0.1:8080", DatabaseURLVar: "DATABASE_URL"}, customer.Mount)
}
