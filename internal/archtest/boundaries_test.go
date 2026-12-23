// Package archtest enforces ADR-0002 import boundaries between binaries.
package archtest

import (
	"os/exec"
	"strings"
	"testing"
)

const mod = "github.com/sohantalukder/patchpilot/"

// forbidden maps each binary to transport packages it must never link.
var forbidden = map[string][]string{
	"cmd/customer-api": {"internal/transport/admin", "internal/transport/delivery"},
	"cmd/admin-api":    {"internal/transport/customer", "internal/transport/delivery", "internal/domain/identity", "internal/store/authstore"},
	"cmd/delivery-api": {"internal/transport/customer", "internal/transport/admin", "internal/transport/status", "internal/platform/rpcx", "internal/gen/", "connectrpc.com/", "internal/domain/identity", "internal/store/authstore"},
	"cmd/worker":       {"internal/transport/"},
	"cmd/migrate":      {"internal/transport/"},
}

func TestBinariesDoNotLinkOtherSurfaces(t *testing.T) {
	for bin, bad := range forbidden {
		out, err := exec.Command("go", "list", "-deps", "-f", "{{.ImportPath}}", "../../"+bin).CombinedOutput()
		if err != nil {
			t.Fatalf("go list %s: %v\n%s", bin, err, out)
		}
		deps := strings.Split(strings.TrimSpace(string(out)), "\n")
		if !contains(deps, mod+"internal/platform/config") {
			t.Fatalf("%s: dependency listing looks wrong (no platform/config): %v", bin, deps)
		}
		for _, d := range deps {
			for _, b := range bad {
				// Entries whose first segment has a dot are external modules;
				// the rest are paths inside this module.
				if !strings.Contains(strings.SplitN(b, "/", 2)[0], ".") {
					b = mod + b
				}
				if strings.HasPrefix(d, b) {
					t.Errorf("%s must not import %s", bin, d)
				}
			}
		}
	}
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
