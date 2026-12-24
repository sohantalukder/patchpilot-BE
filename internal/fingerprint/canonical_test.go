package fingerprint

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func validInputs() Inputs {
	return Inputs{
		Schema: 1, SDKProtocol: 1, Platform: Android, BuildVariant: "release",
		Framework: "react-native", FrameworkVersion: "0.89.1", Engine: "hermes", EngineVersion: "260318099.0.9",
		NewArchitecture: true, NativeModules: []string{"@scope/native@1.0.0", "react-native-safe-area-context@5.6.0"},
		NativeLockDigest: strings.Repeat("a", 64), NativeSourceDigest: strings.Repeat("b", 64),
		ABIs: []string{"arm64-v8a", "x86_64"},
	}
}

// The canonical bytes and fingerprint are part of the protocol: changing them
// orphans every registered runtime, so this golden test must never be updated casually.
func TestCanonicalBytesAndFingerprintAreStable(t *testing.T) {
	want := `{"abis":["arm64-v8a","x86_64"],"buildVariant":"release","engine":"hermes","engineVersion":"260318099.0.9",` +
		`"framework":"react-native","frameworkVersion":"0.89.1","nativeLockDigest":"` + strings.Repeat("a", 64) + `",` +
		`"nativeModules":["@scope/native@1.0.0","react-native-safe-area-context@5.6.0"],"nativeSourceDigest":"` + strings.Repeat("b", 64) + `",` +
		`"newArchitecture":true,"platform":"android","schema":1,"sdkProtocol":1}`
	if got := string(Canonical(validInputs())); got != want {
		t.Fatalf("canonical bytes changed:\n got %s\nwant %s", got, want)
	}
	// Cross-checked with `printf '<canonical bytes>' | shasum -a 256`.
	if got := Of(validInputs()); got != "rn1-410c44c00bdabf14be6505edd3b2451e8e04d83939fd8dc6e3704241e8c1910f" {
		t.Fatalf("fingerprint changed: %s", got)
	}
}

func TestNilAndEmptyListsEncodeTheSame(t *testing.T) {
	a, b := validInputs(), validInputs()
	a.Platform, b.Platform = IOS, IOS
	a.ABIs, b.ABIs = nil, []string{}
	if Of(a) != Of(b) {
		t.Fatal("nil and empty ABIs must hash the same")
	}
}

func TestValidateAcceptsTheSupportedLine(t *testing.T) {
	if err := validInputs().Validate(); err != nil {
		t.Fatal(err)
	}
	ios := validInputs()
	ios.Platform, ios.ABIs, ios.BuildVariant = IOS, nil, "Release"
	if err := ios.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateRejects(t *testing.T) {
	cases := map[string]func(*Inputs){
		"schema":               func(in *Inputs) { in.Schema = 2 },
		"platform":             func(in *Inputs) { in.Platform = "windows" },
		"framework":            func(in *Inputs) { in.Framework = "expo" },
		"older RN":             func(in *Inputs) { in.FrameworkVersion = "0.88.9" },
		"newer RN":             func(in *Inputs) { in.FrameworkVersion = "0.90.0" },
		"RN prerelease":        func(in *Inputs) { in.FrameworkVersion = "0.89.0-rc.1" },
		"jsc":                  func(in *Inputs) { in.Engine = "jsc" },
		"empty engine version": func(in *Inputs) { in.EngineVersion = "" },
		"old architecture":     func(in *Inputs) { in.NewArchitecture = false },
		"short digest":         func(in *Inputs) { in.NativeLockDigest = "abc" },
		"uppercase digest":     func(in *Inputs) { in.NativeSourceDigest = strings.Repeat("A", 64) },
		"variant chars":        func(in *Inputs) { in.BuildVariant = "release;rm" },
		"sdk protocol":         func(in *Inputs) { in.SDKProtocol = 2 },
		"unsorted modules":     func(in *Inputs) { in.NativeModules = []string{"b@1", "a@1"} },
		"duplicate modules":    func(in *Inputs) { in.NativeModules = []string{"a@1", "a@1"} },
		"bad module ref":       func(in *Inputs) { in.NativeModules = []string{"A B@1"} },
		"no android abis":      func(in *Inputs) { in.ABIs = nil },
		"unknown abi":          func(in *Inputs) { in.ABIs = []string{"mips"} },
		"ios with abis":        func(in *Inputs) { in.Platform = IOS },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			in := validInputs()
			change(&in)
			if err := in.Validate(); !errors.Is(err, ErrInvalid) {
				t.Fatalf("err = %v, want ErrInvalid", err)
			}
		})
	}
}

func removeAll(t *testing.T, dir, rel string) {
	t.Helper()
	if err := os.RemoveAll(filepath.Join(dir, filepath.FromSlash(rel))); err != nil {
		t.Fatal(err)
	}
}
