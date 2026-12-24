package fingerprint

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// ErrUnsupported means the project is not a bare React Native app on the supported line.
var ErrUnsupported = errors.New("unsupported project")

type packageJSON struct {
	Name         string            `json:"name"`
	Version      string            `json:"version"`
	Dependencies map[string]string `json:"dependencies"`
}

func readPackage(path string) (packageJSON, error) {
	var p packageJSON
	b, err := os.ReadFile(path)
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return p, fmt.Errorf("%s: %w", path, err)
	}
	return p, nil
}

// CheckProject confirms dir is a bare React Native project: a package.json
// that depends on react-native and nothing marks it as Expo. It doesn't need
// node_modules, so it works before an install.
func CheckProject(dir string) error {
	_, err := checkProject(dir)
	return err
}

func checkProject(dir string) (packageJSON, error) {
	root, err := readPackage(filepath.Join(dir, "package.json"))
	if err != nil {
		return root, fmt.Errorf("%w: no readable package.json in %s: %v", ErrUnsupported, dir, err)
	}
	if err := rejectExpo(dir, root); err != nil {
		return root, err
	}
	if _, ok := root.Dependencies["react-native"]; !ok {
		return root, fmt.Errorf("%w: react-native is not a dependency in package.json", ErrUnsupported)
	}
	return root, nil
}

// expoPackages mark an Expo project; Expo's update protocol is out of scope (ADR-0001).
var expoPackages = []string{"expo", "expo-updates"}

// rejectExpo refuses projects that depend on Expo or configure it in app.json.
func rejectExpo(dir string, root packageJSON) error {
	for _, name := range expoPackages {
		if _, ok := root.Dependencies[name]; ok {
			return fmt.Errorf("%w: Expo projects are not supported (dependency %q); PatchPilot works with bare React Native", ErrUnsupported, name)
		}
	}
	b, err := os.ReadFile(filepath.Join(dir, "app.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var appJSON map[string]json.RawMessage
	if json.Unmarshal(b, &appJSON) == nil {
		if _, ok := appJSON["expo"]; ok {
			return fmt.Errorf("%w: Expo projects are not supported (app.json has an \"expo\" key)", ErrUnsupported)
		}
	}
	return nil
}

// installedVersion reads a dependency's version from node_modules.
func installedVersion(dir, name string) (string, error) {
	p, err := readPackage(filepath.Join(dir, "node_modules", name, "package.json"))
	if errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("%w: %s is not installed (run your package manager's install)", ErrUnsupported, name)
	}
	return p.Version, err
}

// hermesCompilerVersion finds hermes-compiler at the top level or under react-native.
func hermesCompilerVersion(dir string) (string, error) {
	for _, path := range []string{
		filepath.Join(dir, "node_modules", "hermes-compiler", "package.json"),
		filepath.Join(dir, "node_modules", "react-native", "node_modules", "hermes-compiler", "package.json"),
	} {
		p, err := readPackage(path)
		if err == nil {
			return p.Version, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	return "", fmt.Errorf("%w: hermes-compiler is not installed; React Native %s ships it", ErrUnsupported, SupportedLine)
}

// nativeModules lists direct dependencies that ship native code (an android/
// directory or a podspec), as sorted name@version. react-native itself is
// covered by frameworkVersion. Autolinking only links direct dependencies.
func nativeModules(dir string, root packageJSON) ([]string, error) {
	out := []string{}
	for name := range root.Dependencies {
		if name == "react-native" {
			continue
		}
		pkgDir := filepath.Join(dir, "node_modules", name)
		native, err := hasNativeCode(pkgDir)
		if err != nil || !native {
			continue
		}
		version, err := installedVersion(dir, name)
		if err != nil {
			return nil, err
		}
		out = append(out, name+"@"+version)
	}
	slices.Sort(out)
	return out, nil
}

func hasNativeCode(pkgDir string) (bool, error) {
	if info, err := os.Stat(filepath.Join(pkgDir, "android")); err == nil && info.IsDir() {
		return true, nil
	}
	specs, err := filepath.Glob(filepath.Join(pkgDir, "*.podspec"))
	return len(specs) > 0, err
}
