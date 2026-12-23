// Command admin-api: Private staff administration API.
package main

import (
	"github.com/sohantalukder/patchpilot/internal/platform/config"
	"github.com/sohantalukder/patchpilot/internal/platform/service"
)

func main() {
	service.Main("admin-api", config.Spec{DefaultHTTPAddr: "127.0.0.1:8081", DatabaseURLVar: "DATABASE_URL"})
}
