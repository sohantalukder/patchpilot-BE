package monitor

import (
	"errors"
	"sort"
	"unicode/utf8"
)

// Package is one dependency of an app build (monitor-v1 "Build packages").
type Package struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// MaxPackages is how many packages one build may list.
const MaxPackages = 2000

// ErrPackages says a package list breaks a limit.
var ErrPackages = errors.New("a build lists 1 to 2,000 packages, each with a name of 1 to 214 bytes and a version of 1 to 64 bytes, as valid text")

// CleanPackages checks a build's packages and returns them sorted by name and
// version without duplicates.
func CleanPackages(in []Package) ([]Package, error) {
	if len(in) < 1 || len(in) > MaxPackages {
		return nil, ErrPackages
	}
	seen := map[Package]bool{}
	out := make([]Package, 0, len(in))
	for _, p := range in {
		if p.Name == "" || len(p.Name) > 214 || p.Version == "" || len(p.Version) > 64 || !utf8.ValidString(p.Name+p.Version) ||
			clean(p.Name, 214) != p.Name || clean(p.Version, 64) != p.Version {
			return nil, ErrPackages
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Version < out[j].Version
	})
	return out, nil
}
