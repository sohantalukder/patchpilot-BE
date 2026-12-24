package fingerprint

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Collect reads a bare React Native project at dir and returns the inputs for
// platform and buildVariant (ADR-0012). It refuses Expo projects, React Native
// outside the supported line, JSC and the old architecture. The result is
// validated, so Of(result) is the build's fingerprint.
func Collect(dir, platform, buildVariant string) (Inputs, error) {
	root, err := readPackage(filepath.Join(dir, "package.json"))
	if err != nil {
		return Inputs{}, fmt.Errorf("%w: no readable package.json in %s: %v", ErrUnsupported, dir, err)
	}
	if err := rejectExpo(dir, root); err != nil {
		return Inputs{}, err
	}
	if _, ok := root.Dependencies["react-native"]; !ok {
		return Inputs{}, fmt.Errorf("%w: react-native is not a dependency in package.json", ErrUnsupported)
	}
	rnVersion, err := installedVersion(dir, "react-native")
	if err != nil {
		return Inputs{}, err
	}
	hermes, err := hermesCompilerVersion(dir)
	if err != nil {
		return Inputs{}, err
	}
	modules, err := nativeModules(dir, root)
	if err != nil {
		return Inputs{}, err
	}
	in := Inputs{
		Schema: Schema, SDKProtocol: SDKProtocol, Platform: platform, BuildVariant: buildVariant,
		Framework: "react-native", FrameworkVersion: rnVersion, Engine: "hermes", EngineVersion: hermes,
		NewArchitecture: true, NativeModules: modules,
	}
	switch platform {
	case Android:
		err = collectAndroid(dir, &in)
	case IOS:
		err = collectIOS(dir, &in)
	default:
		err = fmt.Errorf("%w: platform must be android or ios", ErrInvalid)
	}
	if err != nil {
		return Inputs{}, err
	}
	return in, in.Validate()
}

func collectAndroid(dir string, in *Inputs) error {
	props, err := gradleProperties(filepath.Join(dir, "android", "gradle.properties"))
	if err != nil {
		return err
	}
	if props["newArchEnabled"] == "false" {
		return fmt.Errorf("%w: newArchEnabled=false; the old architecture is not supported", ErrUnsupported)
	}
	if props["hermesEnabled"] == "false" {
		return fmt.Errorf("%w: hermesEnabled=false; only Hermes is supported", ErrUnsupported)
	}
	in.ABIs = slices.Clone(AndroidABIs)
	if list := props["reactNativeArchitectures"]; list != "" {
		in.ABIs = nil
		for _, abi := range strings.Split(list, ",") {
			in.ABIs = append(in.ABIs, strings.TrimSpace(abi))
		}
		slices.Sort(in.ABIs)
		in.ABIs = slices.Compact(in.ABIs)
	}

	appBuild := existing(dir, "android/app/build.gradle", "android/app/build.gradle.kts")
	if len(appBuild) == 0 {
		return fmt.Errorf("%w: android/app/build.gradle is missing", ErrUnsupported)
	}
	locks := existing(dir,
		"android/build.gradle", "android/build.gradle.kts", "android/settings.gradle", "android/settings.gradle.kts",
		"android/gradle.properties", "android/gradle/libs.versions.toml", "android/app/build.gradle", "android/app/build.gradle.kts")
	lockfiles, err := treeFiles(dir, "android", func(rel string) bool { return !isGradleLockfile(rel) })
	if err != nil {
		return err
	}
	locks = append(locks, lockfiles...)
	slices.Sort(locks)
	if in.NativeLockDigest, err = digestFiles(dir, slices.Compact(locks)); err != nil {
		return err
	}
	sources, err := treeFiles(dir, "android/app/src", nil)
	if err != nil {
		return fmt.Errorf("%w: android/app/src: %v", ErrUnsupported, err)
	}
	in.NativeSourceDigest, err = digestFiles(dir, sources)
	return err
}

// hermesOff matches a Podfile line that turns Hermes off.
var hermesOff = regexp.MustCompile(`:hermes_enabled\s*=>\s*false`)

func collectIOS(dir string, in *Inputs) error {
	lock := existing(dir, "ios/Podfile.lock")
	if len(lock) == 0 {
		return fmt.Errorf("%w: ios/Podfile.lock is missing (run pod install)", ErrUnsupported)
	}
	if podfile, err := os.ReadFile(filepath.Join(dir, "ios", "Podfile")); err == nil && hermesOff.Match(podfile) {
		return fmt.Errorf("%w: the Podfile disables Hermes; only Hermes is supported", ErrUnsupported)
	}
	var err error
	if in.NativeLockDigest, err = digestFiles(dir, lock); err != nil {
		return err
	}
	sources, err := treeFiles(dir, "ios", func(rel string) bool {
		return rel == "ios/Podfile.lock" || strings.HasSuffix(rel, ".xcode.env.local")
	})
	if err != nil {
		return err
	}
	in.ABIs = []string{}
	in.NativeSourceDigest, err = digestFiles(dir, sources)
	return err
}

// gradleProperties reads key=value lines; a missing file is an empty set.
func gradleProperties(path string) (map[string]string, error) {
	out := map[string]string{}
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out, sc.Err()
}
