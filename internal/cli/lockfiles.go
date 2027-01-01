package cli

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/sohantalukder/patchpilot/internal/cli/apiclient"
)

// readLockfile reads the packages of one lockfile by its name: pubspec.lock,
// package-lock.json (lockfile versions 2 and 3), yarn.lock (v1 and Berry) or
// Podfile.lock (monitor-v1 "Build packages").
func readLockfile(path string) ([]apiclient.BuildPackage, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []apiclient.BuildPackage
	switch filepath.Base(path) {
	case "pubspec.lock":
		out, err = pubspecLock(b)
	case "package-lock.json":
		out, err = npmLock(b)
	case "yarn.lock":
		out = yarnLock(b)
	case "Podfile.lock":
		out, err = podfileLock(b)
	default:
		return nil, fmt.Errorf("%s: give a pubspec.lock, package-lock.json, yarn.lock or Podfile.lock", path)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s lists no packages", path)
	}
	return out, nil
}

func pubspecLock(b []byte) ([]apiclient.BuildPackage, error) {
	var f struct {
		Packages map[string]struct {
			Version string `yaml:"version"`
		} `yaml:"packages"`
	}
	if err := yaml.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("not a pubspec.lock: %w", err)
	}
	var out []apiclient.BuildPackage
	for name, p := range f.Packages {
		out = append(out, apiclient.BuildPackage{Name: name, Version: p.Version})
	}
	return out, nil
}

func npmLock(b []byte) ([]apiclient.BuildPackage, error) {
	var f struct {
		LockfileVersion int `json:"lockfileVersion"`
		Packages        map[string]struct {
			Version string `json:"version"`
			Link    bool   `json:"link"`
		} `json:"packages"`
	}
	if err := json.Unmarshal(b, &f); err != nil || f.LockfileVersion < 2 {
		return nil, fmt.Errorf("not a package-lock.json of lockfile version 2 or 3; run npm install with npm 7 or later")
	}
	var out []apiclient.BuildPackage
	for key, p := range f.Packages {
		i := strings.LastIndex(key, "node_modules/")
		if i < 0 || p.Link || p.Version == "" {
			continue
		}
		out = append(out, apiclient.BuildPackage{Name: key[i+len("node_modules/"):], Version: p.Version})
	}
	return out, nil
}

var yarnVersion = regexp.MustCompile(`^\s+version:?\s+"?([^"\s]+)"?\s*$`)

// yarnLock reads entries like `"left-pad@^1.0.0", left-pad@~1.1:` followed by
// an indented version line, in v1 or Berry form.
func yarnLock(b []byte) []apiclient.BuildPackage {
	var out []apiclient.BuildPackage
	name := ""
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
		case !strings.HasPrefix(line, " ") && strings.HasSuffix(line, ":"):
			spec := strings.Trim(strings.SplitN(strings.TrimSuffix(line, ":"), ",", 2)[0], `" `)
			if i := strings.LastIndex(spec, "@"); i > 0 {
				name = spec[:i]
			} else {
				name = ""
			}
		case name != "" && name != "__metadata":
			if m := yarnVersion.FindStringSubmatch(line); m != nil {
				out = append(out, apiclient.BuildPackage{Name: name, Version: m[1]})
				name = ""
			}
		}
	}
	return out
}

var podEntry = regexp.MustCompile(`^(\S+) \(([^)]+)\)$`)

func podfileLock(b []byte) ([]apiclient.BuildPackage, error) {
	var f struct {
		Pods []any `yaml:"PODS"`
	}
	if err := yaml.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("not a Podfile.lock: %w", err)
	}
	var out []apiclient.BuildPackage
	for _, p := range f.Pods {
		entry, ok := p.(string)
		if m, isMap := p.(map[string]any); isMap {
			for k := range m {
				entry, ok = k, true
			}
		}
		if m := podEntry.FindStringSubmatch(entry); ok && m != nil {
			out = append(out, apiclient.BuildPackage{Name: m[1], Version: m[2]})
		}
	}
	return out, nil
}
