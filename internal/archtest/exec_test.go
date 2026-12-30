package archtest

import (
	"os/exec"
	"strings"
	"testing"
)

// No PatchPilot package in a server binary runs commands (ASVS V1.2.5). The
// Google auth libraries link os/exec for external-account credentials; the
// Play client accepts only service_account keys, so that path is unreachable.
func TestServersDoNotRunCommands(t *testing.T) {
	for _, bin := range []string{"cmd/customer-api", "cmd/admin-api", "cmd/delivery-api", "cmd/ingest-api", "cmd/worker", "cmd/migrate"} {
		out, err := exec.Command("go", "list", "-deps", "-f", `{{.ImportPath}} {{join .Imports " "}}`, "../../"+bin).CombinedOutput()
		if err != nil {
			t.Fatalf("go list %s: %v\n%s", bin, err, out)
		}
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			pkg, imports, _ := strings.Cut(line, " ")
			if strings.HasPrefix(pkg, mod) && contains(strings.Fields(imports), "os/exec") {
				t.Errorf("%s: %s imports os/exec", bin, pkg)
			}
		}
	}
}
