package fingerprint

import (
	"os"
	"path/filepath"
	"testing"
)

// sampleProject writes a minimal bare React Native 0.89 project with one native module.
func sampleProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"package.json":                           `{"name":"sample","version":"1.0.0","dependencies":{"react":"19.2.0","react-native":"0.89.1","react-native-safe-area-context":"5.6.0","lodash":"4.17.21"}}`,
		"node_modules/react-native/package.json": `{"name":"react-native","version":"0.89.1"}`,
		"node_modules/react-native/node_modules/hermes-compiler/package.json": `{"name":"hermes-compiler","version":"260318099.0.9"}`,
		"node_modules/react-native-safe-area-context/package.json":            `{"name":"react-native-safe-area-context","version":"5.6.0"}`,
		"node_modules/react-native-safe-area-context/android/build.gradle":    "// native",
		"node_modules/lodash/package.json":                                    `{"name":"lodash","version":"4.17.21"}`,
		"index.js":                                                            "console.log('hello')",
		"android/build.gradle":                                                "buildscript {}",
		"android/settings.gradle":                                             "include ':app'",
		"android/gradle.properties":                                           "newArchEnabled=true\nhermesEnabled=true\nreactNativeArchitectures=arm64-v8a,x86_64\n",
		"android/app/build.gradle":                                            "android { namespace 'com.example.sample' }",
		"android/app/src/main/AndroidManifest.xml":                            "<manifest/>",
		"android/app/src/main/java/com/example/sample/MainActivity.kt":        "class MainActivity",
		"android/app/build/generated/junk.txt":                                "generated",
		"ios/Podfile":                                                         "platform :ios, '16.0'",
		"ios/Podfile.lock":                                                    "PODS:\n  - React-Core (0.89.1)\n",
		"ios/Sample/AppDelegate.swift":                                        "class AppDelegate {}",
		"ios/Pods/Manifest.lock":                                              "pods",
		"ios/build/out.txt":                                                   "generated",
	}
	for rel, body := range files {
		write(t, dir, rel, body)
	}
	return dir
}

func write(t *testing.T, dir, rel, body string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustCollect(t *testing.T, dir, platform string) Inputs {
	t.Helper()
	in, err := Collect(dir, platform, "release")
	if err != nil {
		t.Fatalf("Collect(%s): %v", platform, err)
	}
	return in
}
