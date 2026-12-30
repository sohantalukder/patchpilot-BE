// Package archtest enforces ADR-0002 import boundaries between binaries.
package archtest

import (
	"os/exec"
	"strings"
	"testing"
)

const mod = "github.com/sohantalukder/patchpilot/"

// forbidden maps each binary to packages it must never link. Customer and
// staff sign-in share internal/domain/identity and internal/transport/websession,
// but each binary links only its own store and RPC contract (ADR-0003).
var forbidden = map[string][]string{
	"cmd/customer-api": {"internal/worker", "internal/store/workerstore", "internal/domain/delivery", "internal/store/deliverystore", "internal/transport/admin", "internal/transport/delivery", "internal/transport/ingest", "internal/store/ingeststore", "internal/store/staffstore", "internal/domain/staffroles", "internal/gen/admin/"},
	"cmd/admin-api":    {"internal/worker", "internal/store/workerstore", "internal/domain/delivery", "internal/store/deliverystore", "internal/transport/customer", "internal/transport/delivery", "internal/store/authstore", "internal/store/tenantstore", "internal/domain/tenancy", "internal/gen/customer/", "internal/transport/ingest", "internal/store/ingeststore", "internal/domain/monitor"},
	"cmd/delivery-api": {"internal/worker", "internal/store/workerstore", "internal/transport/customer", "internal/transport/admin", "internal/transport/status", "internal/transport/websession", "internal/platform/rpcx", "internal/gen/", "connectrpc.com/", "internal/domain/identity", "internal/domain/tenancy", "internal/domain/authz", "internal/domain/staffroles", "internal/store/authstore", "internal/store/staffstore", "internal/store/tenantstore", "internal/transport/ingest", "internal/store/ingeststore"},
	// ingest-api links only its own surface and the monitor domain: no other store, no RPC, no tenant authorization (ADR-0036).
	"cmd/ingest-api": {"internal/worker", "internal/store/workerstore", "internal/domain/delivery", "internal/store/deliverystore", "internal/transport/customer", "internal/transport/admin", "internal/transport/delivery", "internal/transport/status", "internal/transport/websession", "internal/platform/rpcx", "internal/gen/", "connectrpc.com/", "internal/domain/identity", "internal/domain/tenancy", "internal/domain/authz", "internal/domain/staffroles", "internal/store/authstore", "internal/store/staffstore", "internal/store/tenantstore"},
	"cmd/worker":     {"internal/transport/", "internal/store/deliverystore", "internal/store/authstore", "internal/store/staffstore", "internal/store/tenantstore", "internal/domain/tenancy", "internal/domain/identity"},
	"cmd/migrate":    {"internal/transport/"},
	// The CLI runs on customer machines and CI: only the generated REST client and the fingerprint package.
	"cmd/patchpilot": {"internal/transport/", "internal/store/", "internal/domain/", "internal/platform/", "internal/gen/", "connectrpc.com/", "github.com/jackc/"},
}

func TestBinariesDoNotLinkOtherSurfaces(t *testing.T) {
	for bin, bad := range forbidden {
		out, err := exec.Command("go", "list", "-deps", "-f", "{{.ImportPath}}", "../../"+bin).CombinedOutput()
		if err != nil {
			t.Fatalf("go list %s: %v\n%s", bin, err, out)
		}
		deps := strings.Split(strings.TrimSpace(string(out)), "\n")
		// Guard against an empty or wrong listing: every service links its config;
		// the CLI, which has none, links the fingerprint package instead.
		sentinel := mod + "internal/platform/config"
		if bin == "cmd/patchpilot" {
			sentinel = mod + "internal/fingerprint"
		}
		if !contains(deps, sentinel) {
			t.Fatalf("%s: dependency listing looks wrong (no %s): %v", bin, sentinel, deps)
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
