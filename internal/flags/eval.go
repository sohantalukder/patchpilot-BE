// Package flags evaluates signed feature flags (docs/spec/data-protocol-v1.md
// "Flag evaluation"). Evaluation is deterministic and runs on the device, so
// attributes never leave it; the Kotlin and Swift SDKs implement the same rules.
package flags

import (
	"slices"

	"github.com/sohantalukder/patchpilot/internal/signing"
)

// Context is what a device knows about itself when it evaluates a flag.
type Context struct {
	AppID          string            `json:"appId"`
	Platform       string            `json:"platform"`
	Channel        string            `json:"channel"`
	AppVersion     string            `json:"appVersion"`
	InstallationID string            `json:"installationId"`
	Attributes     map[string]string `json:"attributes"`
}

// Evaluate returns the name of the variant f serves in ctx. f must come
// from a verified data manifest: the first rule whose conditions all match
// wins, a split picks by the installation's bucket, and no match serves the default.
func Evaluate(f signing.Flag, ctx Context) string {
	for _, r := range f.Rules {
		if !slices.ContainsFunc(r.Conditions, func(c signing.Condition) bool { return !matches(c, ctx) }) {
			if r.Variant != nil {
				return *r.Variant
			}
			b, acc := Bucket(ctx.AppID, f.Key, f.Seed, ctx.InstallationID), 0
			for _, s := range r.Split {
				if acc += s.BasisPoints; b < acc {
					return s.Variant
				}
			}
		}
	}
	return f.Default
}

// Bucket is the installation's bucket for a flag, 0 to 9999: the rollout
// bucket function with "flag:"+key in place of the channel.
func Bucket(appID, key, seed, installationID string) int {
	return signing.Bucket(appID, "flag:"+key, seed, installationID)
}

// matches reports whether ctx satisfies c. A missing attribute or an app
// version outside the MAJOR[.MINOR[.PATCH]] subset never matches.
func matches(c signing.Condition, ctx Context) bool {
	var got string
	switch c.Field {
	case "platform":
		got = ctx.Platform
	case "channel":
		got = ctx.Channel
	case "attribute":
		v, ok := ctx.Attributes[*c.Name]
		if !ok {
			return false
		}
		got = v
	case "appVersion":
		have, ok := parseVersion(ctx.AppVersion)
		want, _ := parseVersion(*c.Value)
		if !ok {
			return false
		}
		if c.Op == "gte" {
			return have.compare(want) >= 0
		}
		return have.compare(want) < 0
	default:
		return false
	}
	if c.Op == "in" {
		return slices.Contains(c.Values, got)
	}
	return got == *c.Value
}
