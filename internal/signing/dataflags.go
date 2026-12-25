package signing

import (
	"regexp"
	"slices"
	"unicode/utf8"
)

// Limits on feature flags.
const (
	MaxFlags          = 200
	MaxVariants       = 20
	MaxRules          = 20
	MaxConditions     = 10
	MaxInValues       = 50
	MaxAttributeValue = 256
)

// Flag is a feature flag: named typed variants, a default, and ordered
// rules. internal/flags evaluates it.
type Flag struct {
	Key      string                `json:"key"`
	Variants map[string]TypedValue `json:"variants"`
	Default  string                `json:"default"`
	Seed     string                `json:"seed"`
	Rules    []Rule                `json:"rules"`
}

// Rule serves Variant, or picks from Split by bucket, when every condition matches.
type Rule struct {
	Conditions []Condition `json:"conditions"`
	Split      []Split     `json:"split,omitzero"`
	Variant    *string     `json:"variant,omitzero"`
}

// Split gives a variant a share of installations in basis points.
type Split struct {
	Variant     string `json:"variant"`
	BasisPoints int    `json:"basisPoints"`
}

// Condition compares one device property with Value (eq, gte, lt) or Values (in).
// Name is set for the "attribute" field only.
type Condition struct {
	Field  string   `json:"field"`
	Name   *string  `json:"name,omitzero"`
	Op     string   `json:"op"`
	Value  *string  `json:"value,omitzero"`
	Values []string `json:"values,omitzero"`
}

var (
	// keyPattern names config keys and flags.
	keyPattern = regexp.MustCompile(`^[a-z][a-zA-Z0-9_.]{0,63}$`)
	// ConfigKeyPattern is what config keys and flag keys look like.
	ConfigKeyPattern = keyPattern
	variantPattern   = regexp.MustCompile(`^[a-z][a-zA-Z0-9_-]{0,31}$`)
	attrPattern      = regexp.MustCompile(`^[a-z][a-zA-Z0-9_]{0,31}$`)
	// AppVersionPattern is the app version subset conditions compare:
	// MAJOR[.MINOR[.PATCH]], each 0 to 999999999 without leading zeros.
	AppVersionPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})(\.(0|[1-9][0-9]{0,8})){0,2}$`)
)

func (f *Flag) check() error {
	switch {
	case !keyPattern.MatchString(f.Key):
		return fail(ErrParse, "invalid flag key %q", f.Key)
	case len(f.Variants) < 1 || len(f.Variants) > MaxVariants:
		return fail(ErrParse, "flag %s: 1 to %d variants", f.Key, MaxVariants)
	case f.Variants[f.Default].Type == "":
		return fail(ErrParse, "flag %s: default must name a variant", f.Key)
	case !seedPattern.MatchString(f.Seed):
		return fail(ErrParse, "flag %s: seed must be 16 to 128 letters, digits, '_' or '-'", f.Key)
	case f.Rules == nil || len(f.Rules) > MaxRules:
		return fail(ErrParse, "flag %s: rules is a list of 0 to %d", f.Key, MaxRules)
	}
	for name, v := range f.Variants {
		if !variantPattern.MatchString(name) {
			return fail(ErrParse, "flag %s: invalid variant name %q", f.Key, name)
		}
		if v.Type != f.Variants[f.Default].Type {
			return fail(ErrParse, "flag %s: every variant has the same type", f.Key)
		}
		if err := v.check(); err != nil {
			return err
		}
	}
	for _, r := range f.Rules {
		if err := r.check(f); err != nil {
			return err
		}
	}
	return nil
}

func (r *Rule) check(f *Flag) error {
	if r.Conditions == nil || len(r.Conditions) > MaxConditions {
		return fail(ErrParse, "flag %s: conditions is a list of 0 to %d", f.Key, MaxConditions)
	}
	for _, c := range r.Conditions {
		if err := c.check(); err != nil {
			return err
		}
	}
	if (r.Split == nil) == (r.Variant == nil) {
		return fail(ErrParse, "flag %s: a rule has exactly one of split and variant", f.Key)
	}
	if r.Variant != nil {
		if f.Variants[*r.Variant].Type == "" {
			return fail(ErrParse, "flag %s: rule names unknown variant", f.Key)
		}
		return nil
	}
	if len(r.Split) < 1 || len(r.Split) > MaxVariants {
		return fail(ErrParse, "flag %s: a split has 1 to %d entries", f.Key, MaxVariants)
	}
	sum, seen := 0, map[string]bool{}
	for _, s := range r.Split {
		if f.Variants[s.Variant].Type == "" || seen[s.Variant] || s.BasisPoints < 1 || s.BasisPoints > 10000 {
			return fail(ErrParse, "flag %s: a split names distinct known variants with 1 to 10000 basis points", f.Key)
		}
		seen[s.Variant] = true
		sum += s.BasisPoints
	}
	if sum != 10000 {
		return fail(ErrParse, "flag %s: split basis points sum to %d, not 10000", f.Key, sum)
	}
	return nil
}

func (c *Condition) check() error {
	var valid func(string) bool
	ops := []string{"eq", "in"}
	switch c.Field {
	case "platform":
		valid = func(s string) bool { return s == "android" || s == "ios" }
	case "channel":
		valid = channelPattern.MatchString
	case "appVersion":
		valid, ops = AppVersionPattern.MatchString, []string{"gte", "lt"}
	case "attribute":
		valid = func(s string) bool { return utf8.ValidString(s) && len(s) <= MaxAttributeValue }
	default:
		return fail(ErrParse, "condition field must be platform, channel, appVersion or attribute")
	}
	switch {
	case (c.Field == "attribute") != (c.Name != nil):
		return fail(ErrParse, "an attribute condition, and only one, names an attribute")
	case c.Name != nil && !attrPattern.MatchString(*c.Name):
		return fail(ErrParse, "invalid attribute name %q", *c.Name)
	case !slices.Contains(ops, c.Op):
		return fail(ErrParse, "%s conditions use %v", c.Field, ops)
	case c.Op == "in":
		if c.Value != nil || len(c.Values) < 1 || len(c.Values) > MaxInValues ||
			len(slices.Compact(slices.Sorted(slices.Values(c.Values)))) != len(c.Values) {
			return fail(ErrParse, "an in condition has values: 1 to %d distinct strings", MaxInValues)
		}
		for _, v := range c.Values {
			if !valid(v) {
				return fail(ErrParse, "invalid %s value %q", c.Field, v)
			}
		}
	case c.Value == nil || c.Values != nil || !valid(*c.Value):
		return fail(ErrParse, "a %s condition has one valid %s value", c.Op, c.Field)
	}
	return nil
}
