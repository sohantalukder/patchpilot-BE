// Command delivery-api: Public device-facing update delivery and event API.
package main

import (
	"github.com/sohantalukder/patchpilot/internal/platform/config"
	"github.com/sohantalukder/patchpilot/internal/platform/service"
)

func main() {
	service.Main("delivery-api", config.Spec{DefaultHTTPAddr: "127.0.0.1:8082", DatabaseURLVar: "DATABASE_URL"})
}
