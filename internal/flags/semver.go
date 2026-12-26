package flags

import (
	"cmp"
	"strconv"
	"strings"

	"github.com/sohantalukder/patchpilot/internal/signing"
)

// version is an app version in the subset conditions compare:
// MAJOR[.MINOR[.PATCH]], missing parts 0, so "1.2" equals "1.2.0".
type version [3]int

// parseVersion reads s, or reports false when s is outside the subset
// (prerelease tags, build metadata, four or more parts, leading zeros).
func parseVersion(s string) (version, bool) {
	var v version
	if !signing.AppVersionPattern.MatchString(s) {
		return v, false
	}
	for i, p := range strings.Split(s, ".") {
		v[i], _ = strconv.Atoi(p) // at most 9 digits, checked by the pattern
	}
	return v, true
}

func (a version) compare(b version) int {
	for i := range a {
		if c := cmp.Compare(a[i], b[i]); c != 0 {
			return c
		}
	}
	return 0
}

// CompareVersions compares two app versions in the subset conditions use
// (MAJOR[.MINOR[.PATCH]]); ok is false when either is outside it.
func CompareVersions(a, b string) (c int, ok bool) {
	va, okA := parseVersion(a)
	vb, okB := parseVersion(b)
	if !okA || !okB {
		return 0, false
	}
	return va.compare(vb), true
}
