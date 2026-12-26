//go:build integration

package integration

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/cli"
	"github.com/sohantalukder/patchpilot/internal/signing"
)

// TestDataWholeFlowThroughTheCLI is the P10 gate flow with the real CLI doing
// every customer step: upload a resource, push a draft, sign it locally with
// the content key, deploy it at 50% and sign the step, then the delivery check
// a device makes, and a signed withdrawal that sends everyone back to defaults.
func TestDataWholeFlowThroughTheCLI(t *testing.T) {
	srv, dl := customerServer(t), deliveryServer(t)
	startWorker(t)
	owner := newCustomer(t, "owner")
	org := newOrgFor(t, orgClient(srv, owner), "Data CLI flow").GetId()
	s := dataApp(t, srv, owner, org, newTrust(t))

	dir := t.TempDir()
	write := func(name string, b []byte) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	key := func(name string, k *ecdsa.PrivateKey) string {
		b, err := signing.EncodePrivateKeyPEM(k)
		if err != nil {
			t.Fatal(err)
		}
		return write(name, b)
	}
	contentKey, deployKey := key("content.pem", s.keys.content), key("deployment.pem", s.keys.deploy)
	write("patchpilot.json", []byte(fmt.Sprintf(`{"appId":%q,"appSlug":"data-cli-flow"}`, s.app)))
	logo := write("logo.png", []byte("\x89PNG\r\n\x1a\ncli logo bytes"))

	pp := func(args ...string) string {
		t.Helper()
		var out, errOut bytes.Buffer
		env := cli.Env{Stdin: strings.NewReader(""), Stdout: &out, Stderr: &errOut, HTTP: http.DefaultClient,
			ConfigDir: filepath.Join(dir, "config"), WorkDir: dir,
			Getenv: func(k string) string {
				return map[string]string{"PATCHPILOT_API_URL": srv.URL, "PATCHPILOT_TOKEN": s.token}[k]
			}}
		if code := cli.Run(context.Background(), args, env); code != 0 {
			t.Fatalf("patchpilot %s: exit %d\n%s%s", strings.Join(args, " "), code, out.String(), errOut.String())
		}
		return out.String()
	}
	find := func(out, pattern string) string {
		t.Helper()
		m := regexp.MustCompile(pattern).FindStringSubmatch(out)
		if m == nil {
			t.Fatalf("%q not in output:\n%s", pattern, out)
		}
		return m[1]
	}

	artifact := find(pp("data", "resource", "add", logo, "--type", "image/png"), `"artifactId": "([^"]+)"`)
	write("data.json", []byte(fmt.Sprintf(`{"platform":"android","schema":{"name":"home","major":1},
 "values":{"banner.text":"From the CLI","maxItems":7},"flags":%s,
 "resources":[{"path":"img/logo.png","artifactId":%q}]}`, testFlags, artifact)))
	number := find(pp("data", "push"), `Revision #(\d+) drafted`)
	pp("data", "sign", number, "--key", contentKey)
	dep := find(pp("deploy", "create", "--track", "data", "--revision", number, "--schema", "home@1", "--channel", "staging", "--max-percent", "50"),
		`Deployment ([^:]+):`)
	pp("deploy", "step", dep, "--percent", "50", "--key", deployKey)

	in := 0
	for i := 0; i < 40; i++ {
		install := fmt.Sprintf("install-cli-%03d", i)
		code, a, _ := dataCheck(t, dl, dataCheckBody(s, "staging", install, 0))
		if code != 200 {
			t.Fatalf("check = %d %v", code, a)
		}
		if a["status"] == "no_update" {
			continue
		}
		d, m := dataDeviceVerify(t, s, a, "staging", 0)
		if string(m.Config["banner.text"].Value) != `"From the CLI"` || len(m.Resources) != 1 || d.RolloutBasisPoints != 5000 {
			t.Fatalf("verified %+v %+v", d, m)
		}
		if !signing.Eligible(signing.Bucket(s.app, "staging", d.RolloutSeed, install), 5000) {
			t.Fatalf("%s got data outside its bucket", install)
		}
		in++
	}
	if in == 0 || in == 40 {
		t.Fatalf("50%% rollout reached %d of 40 installations", in)
	}

	pp("deploy", "step", dep, "--withdraw", "--key", deployKey)
	if _, a, _ := dataCheck(t, dl, dataCheckBody(s, "staging", "install-cli-after", 1)); a["status"] != "withdrawn" || a["data"] != nil {
		t.Fatalf("check after withdrawal = %v, want withdrawn with no data", a)
	}
}
