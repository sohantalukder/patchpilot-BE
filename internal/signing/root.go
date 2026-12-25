package signing

import (
	"crypto/ecdsa"
	"regexp"
	"slices"
	"time"
)

// Root is a root document: the keys an app trusts and the role each holds.
type Root struct {
	Schema    int                `json:"schema"`
	Version   int64              `json:"version"`
	AppID     string             `json:"appId"`
	ExpiresAt string             `json:"expiresAt"`
	Keys      map[string]RootKey `json:"keys"`
	Roles     Roles              `json:"roles"`

	expires time.Time
	pub     map[string]*ecdsa.PublicKey
}

// RootKey is one public key listed in a root.
type RootKey struct {
	Alg       string `json:"alg"`
	PublicKey string `json:"publicKey"`
}

// Roles are the three roles of protocol v1.
type Roles struct {
	Root       Role           `json:"root"`
	Content    Role           `json:"content"`
	Deployment DeploymentRole `json:"deployment"`
}

// Role is a set of keys and how many of them must sign.
type Role struct {
	KeyIDs    []string `json:"keyids"`
	Threshold int      `json:"threshold"`
}

// DeploymentRole also names the channels its keys may deploy to (P5).
type DeploymentRole struct {
	KeyIDs    []string `json:"keyids"`
	Threshold int      `json:"threshold"`
	Channels  []string `json:"channels"`
}

var (
	uuidPattern    = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	channelPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,38}$`)
)

// Expires is when the root stops being valid.
func (r *Root) Expires() time.Time { return r.expires }

// ParseRoot strictly decodes and checks a root payload. It checks no signature.
func ParseRoot(payload []byte) (*Root, error) {
	var r Root
	if err := decodeStrict(payload, &r); err != nil {
		return nil, err
	}
	switch {
	case r.Schema != 1:
		return nil, fail(ErrParse, "root schema must be 1")
	case r.Version < 1:
		return nil, fail(ErrParse, "root version must be at least 1")
	case !uuidPattern.MatchString(r.AppID):
		return nil, fail(ErrParse, "appId must be a lowercase UUID")
	case len(r.Keys) < 1 || len(r.Keys) > MaxKeys:
		return nil, fail(ErrParse, "a root lists 1 to %d keys", MaxKeys)
	}
	var err error
	if r.expires, err = parseTime(r.ExpiresAt); err != nil {
		return nil, err
	}
	r.pub = map[string]*ecdsa.PublicKey{}
	for id, k := range r.Keys {
		if k.Alg != Alg {
			return nil, fail(ErrParse, "key %s: alg must be %s", id, Alg)
		}
		pub, err := ParsePublicKey(k.PublicKey)
		if err != nil {
			return nil, err
		}
		if got, _ := KeyID(pub); got != id {
			return nil, fail(ErrParse, "key %s: the ID is not the SHA-256 of the public key", id)
		}
		r.pub[id] = pub
	}
	for name, role := range map[string]Role{"root": r.Roles.Root, "content": r.Roles.Content,
		"deployment": {KeyIDs: r.Roles.Deployment.KeyIDs, Threshold: r.Roles.Deployment.Threshold}} {
		if err := r.checkRole(name, role); err != nil {
			return nil, err
		}
	}
	for _, id := range r.Roles.Root.KeyIDs {
		if slices.Contains(r.Roles.Content.KeyIDs, id) || slices.Contains(r.Roles.Deployment.KeyIDs, id) {
			return nil, fail(ErrParse, "root keys may not hold another role")
		}
	}
	ch := r.Roles.Deployment.Channels
	if len(ch) < 1 || len(ch) > 32 || len(slices.Compact(slices.Sorted(slices.Values(ch)))) != len(ch) {
		return nil, fail(ErrParse, "deployment names 1 to 32 distinct channels")
	}
	for _, c := range ch {
		if !channelPattern.MatchString(c) {
			return nil, fail(ErrParse, "invalid channel %q", c)
		}
	}
	return &r, nil
}

func (r *Root) checkRole(name string, role Role) error {
	ids := slices.Sorted(slices.Values(role.KeyIDs))
	if len(ids) == 0 || len(slices.Compact(ids)) != len(role.KeyIDs) {
		return fail(ErrParse, "role %s lists distinct key IDs", name)
	}
	for _, id := range role.KeyIDs {
		if r.pub[id] == nil {
			return fail(ErrParse, "role %s names unknown key %s", name, id)
		}
	}
	if role.Threshold < 1 || role.Threshold > len(role.KeyIDs) {
		return fail(ErrParse, "role %s threshold must be 1 to %d", name, len(role.KeyIDs))
	}
	return nil
}

// VerifyRoot checks env as the next root after trusted, or as the first root
// (version 1) when trusted is nil: signed by a threshold of trusted's root
// keys (checked before the payload is parsed), same app, version exactly one
// higher, signed by a threshold of its own root keys, not expired at now.
func VerifyRoot(trusted *Root, env *Envelope, now time.Time) (*Root, error) {
	if env.PayloadType != RootType {
		return nil, fail(ErrPayloadType, "want %s", RootType)
	}
	// Authenticate with the keys already trusted before parsing anything new.
	// A first root can only be parsed first: its own keys are inside it.
	if trusted != nil {
		if err := threshold(env, trusted, trusted.Roles.Root); err != nil {
			return nil, err
		}
	}
	payload, err := env.PayloadBytes()
	if err != nil {
		return nil, err
	}
	next, err := ParseRoot(payload)
	if err != nil {
		return nil, err
	}
	switch {
	case trusted == nil && next.Version != 1:
		return nil, fail(ErrVersion, "the first root must be version 1")
	case trusted != nil && next.AppID != trusted.AppID:
		return nil, fail(ErrApp, "root is for another app")
	case trusted != nil && next.Version != trusted.Version+1:
		return nil, fail(ErrVersion, "root version must be %d", trusted.Version+1)
	}
	if err := threshold(env, next, next.Roles.Root); err != nil {
		return nil, err
	}
	if !now.Before(next.expires) {
		return nil, fail(ErrExpired, "root expired at %s", next.ExpiresAt)
	}
	return next, nil
}

// SelfSigned checks that a threshold of r's own root keys signed env. A device
// does this for the root embedded in its store build, whose version may be above 1
// because the binary's signature vouches for it (ADR-0016 §3).
func SelfSigned(r *Root, env *Envelope) error {
	if env.PayloadType != RootType {
		return fail(ErrPayloadType, "want %s", RootType)
	}
	return threshold(env, r, r.Roles.Root)
}

// threshold checks that role's threshold of r's keys signed env. Every
// signature by a key the role lists must verify: a bad one means tampering.
func threshold(env *Envelope, r *Root, role Role) error {
	allowed := map[string]*ecdsa.PublicKey{}
	for _, id := range role.KeyIDs {
		allowed[id] = r.pub[id]
	}
	ok, err := env.signers(allowed)
	if err != nil {
		return err
	}
	for _, s := range env.Signatures {
		if allowed[s.KeyID] != nil && !ok[s.KeyID] {
			return fail(ErrSignature, "signature by %s does not verify", s.KeyID)
		}
	}
	if len(ok) < role.Threshold {
		return fail(ErrThreshold, "%d of the required %d keys signed", len(ok), role.Threshold)
	}
	return nil
}

// timePattern pins the shape; time.Parse alone would also accept fractions.
var timePattern = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$`)

func parseTime(s string) (time.Time, error) {
	t, err := time.Parse("2006-01-02T15:04:05Z", s)
	if err != nil || !timePattern.MatchString(s) {
		return time.Time{}, fail(ErrParse, "times are RFC 3339 UTC without fractions, like 2027-01-02T03:04:05Z")
	}
	return t, nil
}
