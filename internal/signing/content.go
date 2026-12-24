package signing

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// FormatRNHermesV1 is the only content format in protocol v1 (ADR-0001).
const FormatRNHermesV1 = "rn-hermes-bundle-v1"

// Manifest is a content manifest: exactly what one update consists of and
// which native runtime it runs on.
type Manifest struct {
	ManifestVersion int        `json:"manifestVersion"`
	AppID           string     `json:"appId"`
	Platform        string     `json:"platform"`
	RuntimeID       string     `json:"runtimeId"`
	UpdateID        string     `json:"updateId"`
	Format          string     `json:"format"`
	Entry           string     `json:"entry"`
	DataSchema      DataSchema `json:"dataSchema"`
	Artifacts       []Artifact `json:"artifacts"`
	CreatedAt       string     `json:"createdAt"`
}

// DataSchema is the range of app data schema versions the update works with.
type DataSchema struct {
	From int `json:"from"`
	To   int `json:"to"`
}

// Artifact is one file of the update.
type Artifact struct {
	Path      string `json:"path"`
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"sizeBytes"`
}

var digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// MaxArtifactBytes bounds one artifact (the largest kind, a Hermes bundle).
const MaxArtifactBytes = 64 << 20

// BuildManifest sorts the artifacts by path, checks the manifest and
// returns its canonical bytes: the bytes that get signed and stored.
func BuildManifest(m Manifest) ([]byte, error) {
	m.Artifacts = slices.Clone(m.Artifacts)
	slices.SortFunc(m.Artifacts, func(a, b Artifact) int { return strings.Compare(a.Path, b.Path) })
	if err := m.check(); err != nil {
		return nil, err
	}
	return json.Marshal(m)
}

// ParseManifest strictly decodes and checks a manifest payload. It checks no signature.
func ParseManifest(payload []byte) (*Manifest, error) {
	var m Manifest
	if err := decodeStrict(payload, &m); err != nil {
		return nil, err
	}
	if err := m.check(); err != nil {
		return nil, err
	}
	return &m, nil
}

func (m *Manifest) check() error {
	switch {
	case m.ManifestVersion != 1:
		return fail(ErrParse, "manifestVersion must be 1")
	case !uuidPattern.MatchString(m.AppID) || !uuidPattern.MatchString(m.RuntimeID) || !uuidPattern.MatchString(m.UpdateID):
		return fail(ErrParse, "appId, runtimeId and updateId must be lowercase UUIDs")
	case m.Platform != "android" && m.Platform != "ios":
		return fail(ErrParse, "platform must be android or ios")
	case m.Format != FormatRNHermesV1:
		return fail(ErrParse, "format must be %s", FormatRNHermesV1)
	case m.DataSchema.From < 0 || m.DataSchema.From > m.DataSchema.To || m.DataSchema.To > 1_000_000:
		return fail(ErrParse, "dataSchema must satisfy 0 <= from <= to <= 1000000")
	case len(m.Artifacts) < 1 || len(m.Artifacts) > MaxArtifacts:
		return fail(ErrParse, "a manifest lists 1 to %d artifacts", MaxArtifacts)
	}
	if _, err := parseTime(m.CreatedAt); err != nil {
		return err
	}
	folded := map[string]bool{}
	entry := false
	for i, a := range m.Artifacts {
		if err := CheckPath(a.Path); err != nil {
			return err
		}
		if i > 0 && m.Artifacts[i-1].Path >= a.Path {
			return fail(ErrParse, "artifacts must be sorted by path without repeats")
		}
		if f := strings.ToLower(a.Path); folded[f] {
			return fail(ErrPath, "%q differs from another path only in case", a.Path)
		} else {
			folded[f] = true
		}
		if !digestPattern.MatchString(a.SHA256) || a.SizeBytes < 1 || a.SizeBytes > MaxArtifactBytes {
			return fail(ErrParse, "artifact %q needs a lowercase hex sha256 and a size of 1 to %d bytes", a.Path, MaxArtifactBytes)
		}
		entry = entry || a.Path == m.Entry
	}
	if !entry {
		return fail(ErrParse, "entry must be one of the artifact paths")
	}
	return nil
}

// CheckPath accepts relative '/'-separated NFC paths of at most MaxPathBytes
// without empty, '.' or '..' segments, backslashes or control characters.
func CheckPath(p string) error {
	if p == "" || len(p) > MaxPathBytes || !utf8.ValidString(p) || !norm.NFC.IsNormalString(p) || strings.ContainsRune(p, '\\') {
		return fail(ErrPath, "%q is not a valid artifact path", p)
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f {
			return fail(ErrPath, "%q contains a control character", p)
		}
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fail(ErrPath, "%q has an empty, '.' or '..' segment", p)
		}
	}
	return nil
}

// VerifyContent checks a content envelope against the app's current root:
// root not expired at now, a threshold of the root's content keys signed the
// exact payload, and the payload is a valid manifest for the root's app.
func VerifyContent(root *Root, env *Envelope, now time.Time) (*Manifest, error) {
	if env.PayloadType != ContentType {
		return nil, fail(ErrPayloadType, "want %s", ContentType)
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
	m, err := ParseManifest(payload)
	if err != nil {
		return nil, err
	}
	if m.AppID != root.AppID {
		return nil, fail(ErrApp, "manifest is for another app")
	}
	return m, nil
}

// CheckTarget reports whether m is for this app, platform and runtime.
func (m *Manifest) CheckTarget(appID, platform, runtimeID string) error {
	if m.AppID != appID || m.Platform != platform || m.RuntimeID != runtimeID {
		return fail(ErrTarget, "update is for %s/%s/%s", m.AppID, m.Platform, m.RuntimeID)
	}
	return nil
}

// CheckBytes reports whether data is exactly artifact a.
func (a Artifact) CheckBytes(data []byte) error {
	sum := sha256.Sum256(data)
	if int64(len(data)) != a.SizeBytes || !bytes.Equal([]byte(hex.EncodeToString(sum[:])), []byte(a.SHA256)) {
		return fail(ErrDigest, "%q does not match its manifest entry", a.Path)
	}
	return nil
}
