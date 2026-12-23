// Command customer-api: Customer management API (tenant-scoped REST).
package main

import (
	"github.com/sohantalukder/patchpilot/internal/platform/config"
	"github.com/sohantalukder/patchpilot/internal/platform/service"
)

func main() {
	service.Main("customer-api", config.Spec{DefaultHTTPAddr: "127.0.0.1:8080", DatabaseURLVar: "DATABASE_URL"})
}
