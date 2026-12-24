package fingerprint

import (
	"errors"
	"slices"
	"testing"
)

func TestCollectReadsABareProject(t *testing.T) {
	dir := sampleProject(t)
	android := mustCollect(t, dir, Android)
	if android.FrameworkVersion != "0.89.1" || android.EngineVersion != "260318099.0.9" {
		t.Fatalf("versions = %q, %q", android.FrameworkVersion, android.EngineVersion)
	}
	if !slices.Equal(android.NativeModules, []string{"react-native-safe-area-context@5.6.0"}) {
		t.Fatalf("native modules = %v (JS-only lodash must not count)", android.NativeModules)
	}
	if !slices.Equal(android.ABIs, []string{"arm64-v8a", "x86_64"}) {
		t.Fatalf("abis = %v", android.ABIs)
	}
	ios := mustCollect(t, dir, IOS)
	if len(ios.ABIs) != 0 || Of(ios) == Of(android) {
		t.Fatal("ios must have no ABIs and a fingerprint distinct from android")
	}
}

func TestJavaScriptChangesKeepTheFingerprint(t *testing.T) {
	dir := sampleProject(t)
	before := Of(mustCollect(t, dir, Android))
	write(t, dir, "index.js", "console.log('changed')")
	write(t, dir, "node_modules/lodash/package.json", `{"name":"lodash","version":"4.17.22"}`)
	write(t, dir, "android/app/build/generated/junk.txt", "regenerated")
	if after := Of(mustCollect(t, dir, Android)); after != before {
		t.Fatal("JS-only and generated changes must not change the fingerprint")
	}
}

func TestNativeChangesChangeTheFingerprint(t *testing.T) {
	cases := map[string]struct {
		platform string
		change   func(t *testing.T, dir string)
	}{
		"android source": {Android, func(t *testing.T, dir string) {
			write(t, dir, "android/app/src/main/java/com/example/sample/MainActivity.kt", "class MainActivity2")
		}},
		"android new native file": {Android, func(t *testing.T, dir string) { write(t, dir, "android/app/src/main/res/values/x.xml", "<r/>") }},
		"android gradle build":    {Android, func(t *testing.T, dir string) { write(t, dir, "android/app/build.gradle", "android { minSdk 26 }") }},
		"android gradle lockfile": {Android, func(t *testing.T, dir string) { write(t, dir, "android/app/gradle.lockfile", "a:b:1") }},
		"android ABI set": {Android, func(t *testing.T, dir string) {
			write(t, dir, "android/gradle.properties", "reactNativeArchitectures=arm64-v8a\n")
		}},
		"native module version": {Android, func(t *testing.T, dir string) {
			write(t, dir, "node_modules/react-native-safe-area-context/package.json", `{"name":"react-native-safe-area-context","version":"5.7.0"}`)
		}},
		"react native patch": {IOS, func(t *testing.T, dir string) {
			write(t, dir, "node_modules/react-native/package.json", `{"name":"react-native","version":"0.89.2"}`)
		}},
		"hermes compiler": {IOS, func(t *testing.T, dir string) {
			write(t, dir, "node_modules/react-native/node_modules/hermes-compiler/package.json", `{"name":"hermes-compiler","version":"260318099.0.10"}`)
		}},
		"ios source":   {IOS, func(t *testing.T, dir string) { write(t, dir, "ios/Sample/AppDelegate.swift", "class AppDelegate2 {}") }},
		"podfile lock": {IOS, func(t *testing.T, dir string) { write(t, dir, "ios/Podfile.lock", "PODS:\n  - React-Core (0.89.2)\n") }},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := sampleProject(t)
			before := Of(mustCollect(t, dir, c.platform))
			c.change(t, dir)
			if Of(mustCollect(t, dir, c.platform)) == before {
				t.Fatal("fingerprint did not change")
			}
		})
	}
}

func TestGeneratedIOSDirectoriesAreIgnored(t *testing.T) {
	dir := sampleProject(t)
	before := Of(mustCollect(t, dir, IOS))
	write(t, dir, "ios/Pods/Manifest.lock", "changed")
	write(t, dir, "ios/build/out.txt", "changed")
	write(t, dir, "ios/Sample.xcodeproj/xcuserdata/me.xcuserdatad/state.plist", "ui state")
	if Of(mustCollect(t, dir, IOS)) != before {
		t.Fatal("Pods, build output and xcuserdata must not count")
	}
}

func TestUnsupportedProjectsAreRefused(t *testing.T) {
	cases := map[string]struct {
		platform string
		change   func(t *testing.T, dir string)
	}{
		"expo dependency": {Android, func(t *testing.T, dir string) {
			write(t, dir, "package.json", `{"dependencies":{"react-native":"0.89.1","expo":"55.0.0"}}`)
		}},
		"expo-updates": {Android, func(t *testing.T, dir string) {
			write(t, dir, "package.json", `{"dependencies":{"react-native":"0.89.1","expo-updates":"30.0.0"}}`)
		}},
		"expo app.json": {IOS, func(t *testing.T, dir string) { write(t, dir, "app.json", `{"expo":{"name":"x"}}`) }},
		"older RN": {Android, func(t *testing.T, dir string) {
			write(t, dir, "node_modules/react-native/package.json", `{"version":"0.88.4"}`)
		}},
		"old architecture": {Android, func(t *testing.T, dir string) { write(t, dir, "android/gradle.properties", "newArchEnabled=false\n") }},
		"jsc on android":   {Android, func(t *testing.T, dir string) { write(t, dir, "android/gradle.properties", "hermesEnabled=false\n") }},
		"jsc on ios": {IOS, func(t *testing.T, dir string) {
			write(t, dir, "ios/Podfile", "use_react_native!(:hermes_enabled => false)")
		}},
		"not react native": {Android, func(t *testing.T, dir string) { write(t, dir, "package.json", `{"dependencies":{"react":"19.2.0"}}`) }},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			dir := sampleProject(t)
			c.change(t, dir)
			_, err := Collect(dir, c.platform, "release")
			if !errors.Is(err, ErrUnsupported) && !errors.Is(err, ErrInvalid) {
				t.Fatalf("err = %v, want unsupported", err)
			}
		})
	}
}

func TestMissingPodfileLockIsExplained(t *testing.T) {
	dir := sampleProject(t)
	write(t, dir, "ios/Podfile.lock", "")
	if _, err := Collect(dir, IOS, "Release"); err != nil {
		t.Fatalf("an empty lockfile is still a lockfile: %v", err)
	}
	dir = sampleProject(t)
	removeAll(t, dir, "ios/Podfile.lock")
	if _, err := Collect(dir, IOS, "Release"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("err = %v, want unsupported (run pod install)", err)
	}
}
