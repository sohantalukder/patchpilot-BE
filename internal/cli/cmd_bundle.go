package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

const bundleUsage = `usage: patchpilot bundle --platform <android|ios> [--entry index.js] [--out <dir>] [--dir <path>]
`

// bundleNames are the file names React Native gives the embedded bundle; an update uses the same name, so assets
// resolve next to it exactly as they do in the store build.
var bundleNames = map[string]string{"android": "index.android.bundle", "ios": "main.jsbundle"}

// bundle builds an update's files with the project's own tools (ADR-0016 §9): React Native's `bundle` command in
// production mode, then the hermesc shipped in the project's hermes-compiler package. It writes
// <out>/bundle/<name> (Hermes bytecode), <out>/bundle/<name>.map (the composed source map) and <out>/assets/, ready for `update create --bundle ... --assets ...`.
func bundle(ctx context.Context, args []string, env Env) error {
	fs := flags("bundle", env)
	platform := fs.String("platform", "", "android or ios")
	entry := fs.String("entry", "index.js", "the app's JavaScript entry file")
	dir := fs.String("dir", env.WorkDir, "the React Native project root")
	out := fs.String("out", "", "output folder (default <dir>/build/patchpilot/<platform>)")
	if err := parse(fs, args); err != nil {
		fmt.Fprint(env.Stderr, bundleUsage)
		return err
	}
	if err := required(fs, map[string]string{"platform": *platform}); err != nil {
		return err
	}
	name, ok := bundleNames[*platform]
	if !ok {
		return fmt.Errorf("platform must be android or ios")
	}
	// The tools run inside --dir, so relative paths must not be resolved twice.
	root, err := filepath.Abs(*dir)
	if err != nil {
		return err
	}
	*dir = root
	if *out == "" {
		*out = filepath.Join(*dir, "build", "patchpilot", *platform)
	}
	if *out, err = filepath.Abs(*out); err != nil {
		return err
	}
	hermesc, err := hermescPath(*dir)
	if err != nil {
		return err
	}
	bundleDir, assetsDir := filepath.Join(*out, "bundle"), filepath.Join(*out, "assets")
	if err := os.RemoveAll(*out); err != nil {
		return err
	}
	for _, d := range []string{bundleDir, assetsDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	js := filepath.Join(*out, name+".js")
	// The same arguments React Native's Gradle plugin and Xcode script use for a Hermes release build.
	rn := exec.CommandContext(ctx, "node", filepath.Join("node_modules", "react-native", "cli.js"), "bundle",
		"--platform", *platform, "--dev", "false", "--minify", "false", "--reset-cache",
		"--entry-file", *entry, "--bundle-output", js, "--assets-dest", assetsDir,
		"--sourcemap-output", js+".map")
	rn.Dir, rn.Stdout, rn.Stderr = *dir, env.Stderr, env.Stderr
	if err := rn.Run(); err != nil {
		return fmt.Errorf("react-native bundle failed: %w", err)
	}
	hbc := filepath.Join(bundleDir, name)
	h := exec.CommandContext(ctx, hermesc, "-emit-binary", "-O", "-max-diagnostic-width=80", "-w", "-output-source-map", "-out", hbc, js)
	h.Dir, h.Stdout, h.Stderr = *dir, env.Stderr, env.Stderr
	if err := h.Run(); err != nil {
		return fmt.Errorf("hermesc failed: %w", err)
	}
	if err := composeMaps(ctx, env, *dir, js+".map", hbc); err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "Wrote %s, %s.map and %s\nNext: patchpilot update create --platform %s --bundle %s --assets %s\n", hbc, hbc, assetsDir, *platform, hbc, assetsDir)
	return nil
}

// composeMaps turns Metro's map and hermesc's <hbc>.map into one map whose columns are bytecode offsets on line 1,
// written to <hbc>.map, with the script React Native's own Xcode phase uses. `update create` uploads it.
func composeMaps(ctx context.Context, env Env, dir, metroMap, hbc string) error {
	script := filepath.Join(dir, "node_modules", "react-native", "scripts", "compose-source-maps.js")
	if _, err := os.Stat(script); err != nil {
		return fmt.Errorf("%s not found, so the source map can't be composed; run npm install in the project", script)
	}
	hermesMap := hbc + ".hermes.map"
	if err := os.Rename(hbc+".map", hermesMap); err != nil {
		return fmt.Errorf("hermesc wrote no source map: %w", err)
	}
	c := exec.CommandContext(ctx, "node", script, metroMap, hermesMap, "-o", hbc+".map")
	c.Dir, c.Stdout, c.Stderr = dir, env.Stderr, env.Stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("composing the source maps failed: %w", err)
	}
	return os.Remove(hermesMap)
}

// hermescPath is the compiler from the project's hermes-compiler package: the version the runtime fingerprint
// records, so the bytecode matches the engine in the store build.
func hermescPath(dir string) (string, error) {
	osDir := map[string]string{"darwin": "osx-bin", "linux": "linux64-bin", "windows": "win64-bin"}[runtime.GOOS]
	exe := "hermesc"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	p := filepath.Join(dir, "node_modules", "hermes-compiler", "hermesc", osDir, exe)
	if _, err := os.Stat(p); err != nil {
		return "", fmt.Errorf("hermesc not found at %s; run npm install in the project", p)
	}
	return p, nil
}
