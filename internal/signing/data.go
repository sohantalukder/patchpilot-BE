package signing

import (
	"encoding/json/v2"
	"maps"
	"path"
	"slices"
	"strings"
	"time"
)

// Limits on a data manifest (spec data-protocol-v1).
const (
	MaxConfigKeys      = 500
	MaxResources       = 200
	MaxResourceBytes   = 10 << 20
	MaxResourcesTotal  = 50 << 20
	MaxSchemaMajor     = 1_000_000
	dataManifestFormat = 1
)

// DataManifest is a signed data revision: config values, feature flags and
// resource files for one app, platform and data schema (major version).
type DataManifest struct {
	DataVersion int                   `json:"dataVersion"`
	AppID       string                `json:"appId"`
	Platform    string                `json:"platform"`
	RevisionID  string                `json:"revisionId"`
	Schema      SchemaRef             `json:"schema"`
	Config      map[string]TypedValue `json:"config"`
	Flags       []Flag                `json:"flags"`
	Resources   []Resource            `json:"resources"`
	CreatedAt   string                `json:"createdAt"`
}

// SchemaRef names a data schema and its major version. Devices take only
// data for the schema and major their store build understands.
type SchemaRef struct {
	Name  string `json:"name"`
	Major int    `json:"major"`
}

// Resource is one non-executable file of a data revision.
type Resource struct {
	Artifact
	ContentType string `json:"contentType"`
}

// ResourceContentTypes are the only resource types; none is executable.
var ResourceContentTypes = []string{"application/json", "text/plain", "image/png", "image/jpeg", "image/webp", "image/svg+xml"}

// executableExts are refused whatever the content type claims.
var executableExts = []string{".js", ".mjs", ".so", ".dex", ".dylib", ".wasm", ".jar", ".apk", ".ipa", ".class", ".bin", ".exe", ".sh"}

// BuildDataManifest sorts flags and resources, checks the manifest and
// returns its canonical bytes: the bytes that get signed and stored.
func BuildDataManifest(m DataManifest) ([]byte, error) {
	if m.Config == nil {
		m.Config = map[string]TypedValue{}
	}
	m.Flags = append([]Flag{}, m.Flags...)
	m.Resources = append([]Resource{}, m.Resources...)
	slices.SortFunc(m.Flags, func(a, b Flag) int { return strings.Compare(a.Key, b.Key) })
	slices.SortFunc(m.Resources, func(a, b Resource) int { return strings.Compare(a.Path, b.Path) })
	if err := m.check(); err != nil {
		return nil, err
	}
	return json.Marshal(m, json.Deterministic(true))
}

// ParseDataManifest strictly decodes and checks a data manifest payload. It checks no signature.
func ParseDataManifest(payload []byte) (*DataManifest, error) {
	var m DataManifest
	if err := decodeStrict(payload, &m); err != nil {
		return nil, err
	}
	if err := m.check(); err != nil {
		return nil, err
	}
	return &m, nil
}

func (m *DataManifest) check() error {
	switch {
	case m.DataVersion != dataManifestFormat:
		return fail(ErrParse, "dataVersion must be 1")
	case !uuidPattern.MatchString(m.AppID) || !uuidPattern.MatchString(m.RevisionID):
		return fail(ErrParse, "appId and revisionId must be lowercase UUIDs")
	case m.Platform != "android" && m.Platform != "ios":
		return fail(ErrParse, "platform must be android or ios")
	case !m.Schema.valid():
		return fail(ErrParse, "schema needs a name like %s and a major of 1 to %d", channelPattern, MaxSchemaMajor)
	case m.Config == nil || len(m.Config) > MaxConfigKeys:
		return fail(ErrParse, "config is an object of 0 to %d keys", MaxConfigKeys)
	case m.Flags == nil || len(m.Flags) > MaxFlags:
		return fail(ErrParse, "flags is a list of 0 to %d", MaxFlags)
	case m.Resources == nil || len(m.Resources) > MaxResources:
		return fail(ErrParse, "resources is a list of 0 to %d", MaxResources)
	}
	if _, err := parseTime(m.CreatedAt); err != nil {
		return err
	}
	for _, k := range slices.Sorted(maps.Keys(m.Config)) {
		if !keyPattern.MatchString(k) {
			return fail(ErrParse, "invalid config key %q", k)
		}
		if err := m.Config[k].check(); err != nil {
			return err
		}
	}
	for i := range m.Flags {
		if i > 0 && m.Flags[i-1].Key >= m.Flags[i].Key {
			return fail(ErrParse, "flags must be sorted by key without repeats")
		}
		if err := m.Flags[i].check(); err != nil {
			return err
		}
	}
	return checkResources(m.Resources)
}

// Valid reports whether s has a valid name and major.
func (s SchemaRef) Valid() bool { return s.valid() }

func (s SchemaRef) valid() bool {
	return channelPattern.MatchString(s.Name) && s.Major >= 1 && s.Major <= MaxSchemaMajor
}

// CheckResourceName refuses a resource path or file name whose last segment
// has an executable extension, compared ignoring case.
func CheckResourceName(name string) error {
	if slices.Contains(executableExts, strings.ToLower(path.Ext(name))) {
		return fail(ErrPath, "%q has an executable file extension", name)
	}
	return nil
}

func checkResources(rs []Resource) error {
	folded := map[string]bool{}
	var total int64
	for i, r := range rs {
		if err := CheckPath(r.Path); err != nil {
			return err
		}
		if i > 0 && rs[i-1].Path >= r.Path {
			return fail(ErrParse, "resources must be sorted by path without repeats")
		}
		if f := strings.ToLower(r.Path); folded[f] {
			return fail(ErrPath, "%q differs from another path only in case", r.Path)
		} else {
			folded[f] = true
		}
		if err := CheckResourceName(r.Path); err != nil {
			return err
		}
		if !slices.Contains(ResourceContentTypes, r.ContentType) {
			return fail(ErrParse, "resource %q: content type %q is not allowed", r.Path, r.ContentType)
		}
		if !digestPattern.MatchString(r.SHA256) || r.SizeBytes < 1 || r.SizeBytes > MaxResourceBytes {
			return fail(ErrParse, "resource %q needs a lowercase hex sha256 and a size of 1 to %d bytes", r.Path, MaxResourceBytes)
		}
		if total += r.SizeBytes; total > MaxResourcesTotal {
			return fail(ErrParse, "resources add up to more than %d bytes", MaxResourcesTotal)
		}
	}
	return nil
}

// VerifyData checks a data envelope against the app's current root: root
// not expired at now, a threshold of the root's content keys signed the
// exact payload, and the payload is a valid data manifest for the root's app.
func VerifyData(root *Root, env *Envelope, now time.Time) (*DataManifest, error) {
	if env.PayloadType != DataType {
		return nil, fail(ErrPayloadType, "want %s", DataType)
	}
	if !now.Before(root.expires) {
		return nil, fail(ErrExpired, "the trusted root expired at %s", root.ExpiresAt)
	}
	if err := threshold(env, root, root.Roles.Content); err != nil {
		return nil, err
	}
	payload, err := env.PayloadBytes()
	if err != nil {
		return nil, err
	}
	m, err := ParseDataManifest(payload)
	if err != nil {
		return nil, err
	}
	if m.AppID != root.AppID {
		return nil, fail(ErrApp, "data manifest is for another app")
	}
	return m, nil
}

// CheckTarget reports whether m is for this app, platform and schema.
func (m *DataManifest) CheckTarget(appID, platform string, schema SchemaRef) error {
	if m.AppID != appID || m.Platform != platform || m.Schema != schema {
		return fail(ErrTarget, "data is for %s/%s/%s@%d", m.AppID, m.Platform, m.Schema.Name, m.Schema.Major)
	}
	return nil
}
