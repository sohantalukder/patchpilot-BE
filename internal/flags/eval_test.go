package flags

import (
	"encoding/json/jsontext"
	"strconv"
	"testing"

	"github.com/sohantalukder/patchpilot/internal/signing"
)

const app = "0190a000-0000-7000-8000-00000000000a"

func str(s string) *string { return &s }

func variants(names ...string) map[string]signing.TypedValue {
	m := map[string]signing.TypedValue{}
	for _, n := range names {
		m[n] = signing.TypedValue{Type: "string", Value: jsontext.Value(`"` + n + `"`)}
	}
	return m
}

func TestEvaluateRules(t *testing.T) {
	f := signing.Flag{Key: "checkout.v2", Variants: variants("off", "beta", "gold", "new"), Default: "off", Seed: "seed-checkout-0001",
		Rules: []signing.Rule{
			{Conditions: []signing.Condition{{Field: "channel", Op: "eq", Value: str("beta")}}, Variant: str("beta")},
			{Conditions: []signing.Condition{
				{Field: "attribute", Name: str("tier"), Op: "in", Values: []string{"gold", "platinum"}},
				{Field: "platform", Op: "eq", Value: str("ios")},
			}, Variant: str("gold")},
			{Conditions: []signing.Condition{
				{Field: "appVersion", Op: "gte", Value: str("2.0.0")},
				{Field: "appVersion", Op: "lt", Value: str("3.0.0")},
			}, Variant: str("new")},
		}}
	base := Context{AppID: app, Platform: "ios", Channel: "production", AppVersion: "1.0.0", InstallationID: "i-1"}
	with := func(change func(*Context)) Context {
		c := base
		c.Attributes = map[string]string{}
		change(&c)
		return c
	}
	for name, c := range map[string]struct {
		ctx  Context
		want string
	}{
		"no rule matches: default":            {base, "off"},
		"first matching rule wins":            {with(func(c *Context) { c.Channel, c.Attributes["tier"] = "beta", "gold" }), "beta"},
		"all conditions match":                {with(func(c *Context) { c.Attributes["tier"] = "platinum" }), "gold"},
		"one condition fails":                 {with(func(c *Context) { c.Attributes["tier"], c.Platform = "gold", "android" }), "off"},
		"missing attribute is false":          {with(func(c *Context) {}), "off"},
		"empty attribute is not missing":      {with(func(c *Context) { c.Attributes["tier"] = "" }), "off"},
		"version at lower bound":              {with(func(c *Context) { c.AppVersion = "2.0.0" }), "new"},
		"version just below upper bound":      {with(func(c *Context) { c.AppVersion = "2.999.999" }), "new"},
		"version at upper bound":              {with(func(c *Context) { c.AppVersion = "3.0.0" }), "off"},
		"version below lower bound":           {with(func(c *Context) { c.AppVersion = "1.99.99" }), "off"},
		"prerelease version never matches":    {with(func(c *Context) { c.AppVersion = "2.1.0-beta" }), "off"},
		"two-part version matches":            {with(func(c *Context) { c.AppVersion = "2.1" }), "new"},
		"one-part version equals x.0.0":       {with(func(c *Context) { c.AppVersion = "2" }), "new"},
		"one-part version at upper bound":     {with(func(c *Context) { c.AppVersion = "3" }), "off"},
		"four-part version never matches":     {with(func(c *Context) { c.AppVersion = "2.1.0.4" }), "off"},
		"numeric not string version ordering": {with(func(c *Context) { c.AppVersion = "2.10.0" }), "new"},
	} {
		if got := Evaluate(f, c.ctx); got != c.want {
			t.Errorf("%s: got %s, want %s", name, got, c.want)
		}
	}
}

// findInstallation returns an installation ID whose bucket for the flag is exactly bucket.
func findInstallation(t *testing.T, key, seed string, bucket int) string {
	t.Helper()
	for i := range 1_000_000 {
		if id := "install-" + strconv.Itoa(i); Bucket(app, key, seed, id) == bucket {
			return id
		}
	}
	t.Fatalf("no installation in bucket %d", bucket)
	return ""
}

func TestEvaluateSplitEdges(t *testing.T) {
	f := signing.Flag{Key: "banner", Variants: variants("a", "b", "c", "off"), Default: "off", Seed: "seed-banner-00001",
		Rules: []signing.Rule{
			{Conditions: []signing.Condition{{Field: "platform", Op: "eq", Value: str("android")}},
				Split: []signing.Split{{Variant: "a", BasisPoints: 2500}, {Variant: "b", BasisPoints: 7499}, {Variant: "c", BasisPoints: 1}}},
		}}
	for bucket, want := range map[int]string{0: "a", 2499: "a", 2500: "b", 9998: "b", 9999: "c"} {
		ctx := Context{AppID: app, Platform: "android", InstallationID: findInstallation(t, f.Key, f.Seed, bucket)}
		if got := Evaluate(f, ctx); got != want {
			t.Errorf("bucket %d: got %s, want %s", bucket, got, want)
		}
	}
	if got := Evaluate(f, Context{AppID: app, Platform: "ios", InstallationID: "install-0"}); got != "off" {
		t.Errorf("split rule applied without its condition: %s", got)
	}
}

func TestBucketIsTheRolloutBucketWithFlagKey(t *testing.T) {
	if Bucket(app, "banner", "seed-banner-00001", "i") != signing.Bucket(app, "flag:banner", "seed-banner-00001", "i") {
		t.Fatal("flag bucket is not the rollout bucket over flag:<key>")
	}
}
