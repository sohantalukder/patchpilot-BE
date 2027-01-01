package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/cli/apiclient"
)

func TestReadLockfile(t *testing.T) {
	cases := map[string]struct {
		body string
		want []apiclient.BuildPackage
	}{
		"pubspec.lock": {`packages:
  dio:
    dependency: "direct main"
    description:
      name: dio
    source: hosted
    version: "5.8.0"
  flutter:
    dependency: "direct main"
    source: sdk
    version: "0.0.0"
sdks:
  dart: ">=3.5.0 <4.0.0"
`, []apiclient.BuildPackage{{Name: "dio", Version: "5.8.0"}, {Name: "flutter", Version: "0.0.0"}}},
		"package-lock.json": {`{"lockfileVersion": 3, "packages": {"": {"name": "shop", "version": "1.0.0"},
  "node_modules/react": {"version": "18.3.1"},
  "node_modules/@babel/core": {"version": "7.26.0"},
  "node_modules/a/node_modules/react": {"version": "17.0.2"},
  "node_modules/local": {"link": true}}}`,
			[]apiclient.BuildPackage{{Name: "@babel/core", Version: "7.26.0"}, {Name: "react", Version: "17.0.2"}, {Name: "react", Version: "18.3.1"}}},
		"yarn.lock": {`# yarn lockfile v1

"@babel/core@^7.0.0", "@babel/core@^7.26.0":
  version "7.26.0"
  resolved "https://registry.yarnpkg.com/x"

left-pad@^1.0.0:
  version "1.3.0"
`, []apiclient.BuildPackage{{Name: "@babel/core", Version: "7.26.0"}, {Name: "left-pad", Version: "1.3.0"}}},
		"Podfile.lock": {`PODS:
  - Alamofire (5.9.1)
  - Firebase/Core (11.4.0):
    - FirebaseCore (~> 11.4.0)
  - FirebaseCore (11.4.0)

DEPENDENCIES:
  - Alamofire
`, []apiclient.BuildPackage{{Name: "Alamofire", Version: "5.9.1"}, {Name: "Firebase/Core", Version: "11.4.0"}, {Name: "FirebaseCore", Version: "11.4.0"}}},
	}
	for name, c := range cases {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte(c.body), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := readLockfile(path)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		sort.Slice(got, func(i, j int) bool { return got[i].Name+got[i].Version < got[j].Name+got[j].Version })
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s = %v, want %v", name, got, c.want)
		}
	}
}

func TestReadLockfileRefuses(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{"Gemfile.lock": "x", "package-lock.json": `{"lockfileVersion": 1, "dependencies": {}}`, "pubspec.lock": "packages: {}\n"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := readLockfile(path); err == nil {
			t.Errorf("%s: read, want an error", name)
		}
	}
}
