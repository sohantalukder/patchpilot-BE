// Package fingerprint defines the runtime fingerprint of a React Native store
// build (ADR-0012): the exact inputs, their validation, the canonical bytes
// and the hash. The server and the CLI share it, so both compute the same value.
package fingerprint

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
)

// Schema is the version of the input set below.
const Schema = 1

// SDKProtocol is the PatchPilot SDK protocol version builds are made for.
const SDKProtocol = 1

// SupportedLine is the React Native minor line this release of PatchPilot supports (ADR-0008).
const SupportedLine = "0.89"

// Platforms.
const (
	Android = "android"
	IOS     = "ios"
)

// AndroidABIs are the ABIs React Native builds by default.
var AndroidABIs = []string{"arm64-v8a", "armeabi-v7a", "x86", "x86_64"}

// Inputs is everything that decides which JavaScript a build can run.
// Field names are the canonical JSON keys.
type Inputs struct {
	ABIs               []string `json:"abis"`
	BuildVariant       string   `json:"buildVariant"`
	Engine             string   `json:"engine"`
	EngineVersion      string   `json:"engineVersion"`
	Framework          string   `json:"framework"`
	FrameworkVersion   string   `json:"frameworkVersion"`
	NativeLockDigest   string   `json:"nativeLockDigest"`
	NativeModules      []string `json:"nativeModules"`
	NativeSourceDigest string   `json:"nativeSourceDigest"`
	NewArchitecture    bool     `json:"newArchitecture"`
	Platform           string   `json:"platform"`
	Schema             int      `json:"schema"`
	SDKProtocol        int      `json:"sdkProtocol"`
}

// ErrInvalid wraps every validation failure; its message is safe to show a caller.
var ErrInvalid = errors.New("invalid runtime inputs")

var (
	supportedVersion = regexp.MustCompile(`^0\.89\.(0|[1-9][0-9]{0,3})$`)
	versionToken     = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z.+-]{0,63}$`)
	digest           = regexp.MustCompile(`^[0-9a-f]{64}$`)
	variant          = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	// npm package name (scoped or not), "@", then a version token.
	moduleRef = regexp.MustCompile(`^(@[a-z0-9~-][a-z0-9._~-]*/)?[a-z0-9~-][a-z0-9._~-]{0,213}@[0-9A-Za-z][0-9A-Za-z.+-]{0,63}$`)
)

// Validate checks every field against ADR-0012. It never changes in.
func (in Inputs) Validate() error {
	fail := func(format string, args ...any) error {
		return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
	}
	switch {
	case in.Schema != Schema:
		return fail("schema must be %d", Schema)
	case in.Platform != Android && in.Platform != IOS:
		return fail("platform must be android or ios")
	case in.Framework != "react-native":
		return fail("framework must be react-native (Expo and other frameworks are not supported)")
	case !supportedVersion.MatchString(in.FrameworkVersion):
		return fail("React Native %q is not supported; use %s.x", in.FrameworkVersion, SupportedLine)
	case in.Engine != "hermes":
		return fail("engine must be hermes")
	case !versionToken.MatchString(in.EngineVersion):
		return fail("engineVersion is missing or malformed")
	case !in.NewArchitecture:
		return fail("the old architecture is not supported")
	case !digest.MatchString(in.NativeLockDigest):
		return fail("nativeLockDigest must be 64 lowercase hex characters")
	case !digest.MatchString(in.NativeSourceDigest):
		return fail("nativeSourceDigest must be 64 lowercase hex characters")
	case !variant.MatchString(in.BuildVariant):
		return fail("buildVariant must be 1 to 64 letters, digits, '_' or '-'")
	case in.SDKProtocol != SDKProtocol:
		return fail("sdkProtocol must be %d", SDKProtocol)
	}
	if err := sortedUnique(in.NativeModules, 500, moduleRef.MatchString); err != nil {
		return fail("nativeModules: %v", err)
	}
	if in.Platform == IOS {
		if len(in.ABIs) != 0 {
			return fail("abis must be empty for ios")
		}
		return nil
	}
	if len(in.ABIs) == 0 {
		return fail("abis must list at least one Android ABI")
	}
	if err := sortedUnique(in.ABIs, len(AndroidABIs), func(s string) bool { return slices.Contains(AndroidABIs, s) }); err != nil {
		return fail("abis: %v", err)
	}
	return nil
}

func sortedUnique(list []string, limit int, ok func(string) bool) error {
	if len(list) > limit {
		return fmt.Errorf("at most %d entries", limit)
	}
	for i, s := range list {
		if !ok(s) {
			return fmt.Errorf("entry %q is not allowed", s)
		}
		if i > 0 && list[i-1] >= s {
			return errors.New("entries must be sorted and unique")
		}
	}
	return nil
}
