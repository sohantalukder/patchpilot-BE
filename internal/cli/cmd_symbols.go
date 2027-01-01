package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/cli/apiclient"
	"github.com/sohantalukder/patchpilot/internal/nativelines"
)

const symbolsUsage = `usage:
  patchpilot symbols upload --platform <android|ios> --bundle <file> --map <file> [--app-version <v>] [--dir <path>]
                                                           upload a store build's JavaScript source map (needs symbols:write)
  patchpilot symbols upload --r8 <mapping.txt> --app-build <versionCode> [--app-version <v>] [--dir <path>]
                                                           upload an Android build's R8 mapping
  patchpilot symbols upload --native <file> [--native <file>...] [--dart-obfuscation-map <map.json>] [--dir <path>]
                                                           convert unstripped .so files or Flutter's --split-debug-info
                                                           app.android-*.symbols files to line tables and upload them;
                                                           with the map Flutter's --save-obfuscation-map wrote, upload it
                                                           for each file's build ID too
  patchpilot symbols upload --dsym <path> [--dsym <path>...] [--dir <path>]
                                                           convert .dSYM bundles (or unstripped Mach-O files) to line
                                                           tables, one per architecture, and upload them for iOS
  patchpilot symbols check --platform <android|ios> --bundle <file> [--dir <path>]
                                                           exit 0 when a ready map exists for the bundle, 3 when not
`

// maxMapBytes is the largest source map the API accepts.
const maxMapBytes = 64 << 20

// errSymbolsMissing means no ready map exists for the bundle; the exit code is 3.
var errSymbolsMissing = errors.New("no ready source map")

// symbols handles `symbols upload` and `symbols check` (ADR-0036 §19).
func symbols(ctx context.Context, args []string, env Env) error {
	if len(args) > 0 && args[0] == "upload" {
		return symbolsUpload(ctx, args[1:], env)
	}
	if len(args) > 0 && args[0] == "check" {
		return symbolsCheck(ctx, args[1:], env)
	}
	fmt.Fprint(env.Stderr, symbolsUsage)
	return errUsage
}

func symbolsUpload(ctx context.Context, args []string, env Env) error {
	fs := flags("symbols upload", env)
	platform := fs.String("platform", "", "android or ios")
	bundleFile := fs.String("bundle", "", "the bundle exactly as it ships in the app")
	mapFile := fs.String("map", "", "the bundle's source map (for Hermes, the composed map)")
	r8File := fs.String("r8", "", "R8's mapping.txt of an Android build")
	appBuild := fs.String("app-build", "", "the Android versionCode the R8 mapping belongs to")
	var natives listFlag
	fs.Var(&natives, "native", "an unstripped .so or a Flutter app.android-*.symbols file; repeat for more")
	dartMap := fs.String("dart-obfuscation-map", "", "the map Flutter's --save-obfuscation-map wrote for the same build as --native")
	var dsyms listFlag
	fs.Var(&dsyms, "dsym", "a .dSYM bundle or an unstripped Mach-O file; repeat for more")
	appVersion := fs.String("app-version", "", "the store version, shown in the console")
	dir := fs.String("dir", env.WorkDir, "the project root")
	if err := parse(fs, args); err != nil {
		return err
	}
	switch {
	case len(dsyms) > 0 && len(natives) == 0 && *r8File == "" && *mapFile == "":
		return symbolsUploadDSYM(ctx, env, *dir, dsyms)
	case len(dsyms) > 0:
		return errors.New("give --dsym on its own")
	case *r8File != "" && len(natives) == 0 && *mapFile == "":
		return symbolsUploadR8(ctx, env, *dir, *r8File, *appBuild, *appVersion)
	case len(natives) > 0 && *r8File == "" && *mapFile == "":
		return symbolsUploadNative(ctx, env, *dir, natives, *dartMap)
	case *dartMap != "":
		return errors.New("--dart-obfuscation-map needs the build's --native symbols files, which name its build IDs")
	case *r8File != "" || len(natives) > 0:
		return errors.New("give one of --map, --r8 or --native per upload")
	}
	if err := required(fs, map[string]string{"platform": *platform, "bundle": *bundleFile, "map": *mapFile}); err != nil {
		return err
	}
	if *platform != "android" && *platform != "ios" {
		return fmt.Errorf("platform must be android or ios, not %q", *platform)
	}
	bundleSum, err := fileSHA256(*bundleFile)
	if err != nil {
		return err
	}
	m, err := readSourceMap(*mapFile)
	if err != nil {
		return err
	}
	project, c, err := projectClient(env, *dir)
	if err != nil {
		return err
	}
	return uploadSymbols(ctx, env, c, project.AppID, *platform, apiclient.JsSourceMap, bundleSum, m, *appVersion)
}

// appBuildPattern is an Android versionCode.
var appBuildPattern = regexp.MustCompile(`^[0-9]{1,19}$`)

func symbolsUploadR8(ctx context.Context, env Env, dir, path, appBuild, appVersion string) error {
	if !appBuildPattern.MatchString(appBuild) {
		return errors.New("--app-build must be the Android versionCode the mapping belongs to, digits only")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if len(b) > maxMapBytes {
		return fmt.Errorf("%s is %d bytes; the API takes symbol files up to 64 MiB", path, len(b))
	}
	if !r8ClassLine.Match(b) {
		return fmt.Errorf("%s is not an R8 mapping: it has no `original.Class -> obfuscated.Name:` line", path)
	}
	project, c, err := projectClient(env, dir)
	if err != nil {
		return err
	}
	return uploadSymbols(ctx, env, c, project.AppID, "android", apiclient.R8Mapping, appBuild, newLocalFile(path, "r8_mapping", b), appVersion)
}

// r8ClassLine is a class line of a ProGuard or R8 mapping.
var r8ClassLine = regexp.MustCompile(`(?m)^[^\s#][^\n]* -> [^\n]*:\r?$`)

func symbolsUploadNative(ctx context.Context, env Env, dir string, paths []string, dartMap string) error {
	type table struct {
		path, buildID string
		data          []byte
	}
	var tables []table
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		t, err := nativelines.FromELF(f)
		f.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		data, err := t.Encode()
		if err != nil {
			return err
		}
		if len(data) > maxMapBytes {
			return fmt.Errorf("%s: its line table is %d bytes; the API takes symbol files up to 64 MiB", p, len(data))
		}
		tables = append(tables, table{p, t.BuildID, data})
	}
	var dm []byte
	if dartMap != "" {
		var err error
		if dm, err = os.ReadFile(dartMap); err != nil {
			return err
		}
		if len(dm) > maxMapBytes {
			return fmt.Errorf("%s is %d bytes; the API takes symbol files up to 64 MiB", dartMap, len(dm))
		}
		var names []string
		if json.Unmarshal(dm, &names) != nil || len(names) == 0 || len(names)%2 != 0 {
			return fmt.Errorf("%s is not a Flutter obfuscation map: a JSON array of original and obfuscated names", dartMap)
		}
	}
	project, c, err := projectClient(env, dir)
	if err != nil {
		return err
	}
	for _, t := range tables {
		fmt.Fprintf(env.Stdout, "%s: build ID %s\n", t.path, t.buildID)
		if err := uploadSymbols(ctx, env, c, project.AppID, "android", apiclient.NativeLines, t.buildID, newLocalFile(t.path, "native_lines", t.data), ""); err != nil {
			return err
		}
		if dm != nil {
			if err := uploadSymbols(ctx, env, c, project.AppID, "android", apiclient.DartObfuscation, t.buildID, newLocalFile(dartMap, "dart_obfuscation", dm), ""); err != nil {
				return err
			}
		}
	}
	return nil
}

// dsymFiles are the DWARF files of a .dSYM bundle (Contents/Resources/DWARF/*), or the path itself when it is a file.
func dsymFiles(path string) ([]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return []string{path}, nil
	}
	out, err := filepath.Glob(filepath.Join(path, "Contents", "Resources", "DWARF", "*"))
	if err != nil || len(out) == 0 {
		return nil, fmt.Errorf("%s has no Contents/Resources/DWARF files: is it a .dSYM bundle?", path)
	}
	return out, nil
}

// symbolsUploadDSYM converts each architecture of each dSYM to a line table keyed by its UUID and uploads it for iOS
// (ADR-0054 §3). Only the line tables leave the machine.
func symbolsUploadDSYM(ctx context.Context, env Env, dir string, paths []string) error {
	type table struct {
		path, uuid string
		data       []byte
	}
	var tables []table
	for _, p := range paths {
		files, err := dsymFiles(p)
		if err != nil {
			return err
		}
		for _, name := range files {
			f, err := os.Open(name)
			if err != nil {
				return err
			}
			ts, err := nativelines.FromMachO(f)
			f.Close()
			if err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			for _, t := range ts {
				data, err := t.Encode()
				if err != nil {
					return err
				}
				if len(data) > maxMapBytes {
					return fmt.Errorf("%s: its line table is %d bytes; the API takes symbol files up to 64 MiB", name, len(data))
				}
				tables = append(tables, table{name, t.BuildID, data})
			}
		}
	}
	project, c, err := projectClient(env, dir)
	if err != nil {
		return err
	}
	for _, t := range tables {
		fmt.Fprintf(env.Stdout, "%s: UUID %s\n", t.path, t.uuid)
		if err := uploadSymbols(ctx, env, c, project.AppID, "ios", apiclient.NativeLines, t.uuid, newLocalFile(t.path, "native_lines", t.data), ""); err != nil {
			return err
		}
	}
	return nil
}

// symbolNoun names a kind in messages.
func symbolNoun(kind apiclient.SymbolFileKind) string {
	switch kind {
	case apiclient.R8Mapping:
		return "R8 mapping"
	case apiclient.NativeLines:
		return "line table"
	case apiclient.DartObfuscation:
		return "Dart obfuscation map"
	}
	return "source map"
}

// debugNoun names what a kind's debug ID is, in messages.
func debugNoun(kind apiclient.SymbolFileKind) string {
	switch kind {
	case apiclient.R8Mapping:
		return "app build"
	case apiclient.NativeLines, apiclient.DartObfuscation:
		return "build ID"
	}
	return "bundle"
}

func symbolsCheck(ctx context.Context, args []string, env Env) error {
	fs := flags("symbols check", env)
	platform := fs.String("platform", "", "android or ios")
	bundleFile := fs.String("bundle", "", "the bundle exactly as it ships in the app")
	dir := fs.String("dir", env.WorkDir, "the React Native project root")
	if err := parse(fs, args); err != nil {
		return err
	}
	if err := required(fs, map[string]string{"platform": *platform, "bundle": *bundleFile}); err != nil {
		return err
	}
	bundleSum, err := fileSHA256(*bundleFile)
	if err != nil {
		return err
	}
	project, c, err := projectClient(env, *dir)
	if err != nil {
		return err
	}
	res, err := c.GetSymbolFileWithResponse(ctx, project.AppID, bundleSum, nil)
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	switch {
	case res.StatusCode() == http.StatusNotFound:
		fmt.Fprintf(env.Stdout, "No source map for %s bundle %s; its stack traces stay unreadable. Upload one with patchpilot symbols upload.\n", *platform, bundleSum)
		return errSymbolsMissing
	case res.JSON200 == nil:
		return apiError(res.StatusCode(), res.Body)
	case res.JSON200.Data.Status != apiclient.SymbolFileStatusReady:
		fmt.Fprintf(env.Stdout, "The source map for bundle %s is %s, not ready.\n", bundleSum, res.JSON200.Data.Status)
		return errSymbolsMissing
	}
	fmt.Fprintf(env.Stdout, "A ready source map exists for %s bundle %s (map sha256 %s).\n", *platform, bundleSum, res.JSON200.Data.MapSha256)
	return nil
}

// fileSHA256 is the hex SHA-256 of a file: for a bundle, the digest the device reports.
func fileSHA256(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return newLocalFile(path, "", b).sha256, nil
}

// readSourceMap reads a map and refuses anything that is not a version 3 source map, before any request.
func readSourceMap(path string) (localFile, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return localFile{}, err
	}
	if len(b) > maxMapBytes {
		return localFile{}, fmt.Errorf("%s is %d bytes; the API takes source maps up to 64 MiB", path, len(b))
	}
	var m struct {
		Version  int     `json:"version"`
		Mappings *string `json:"mappings"`
	}
	if err := json.Unmarshal(b, &m); err != nil || m.Version != 3 || m.Mappings == nil {
		return localFile{}, fmt.Errorf("%s is not a source map: it must be a JSON object with \"version\": 3 and a \"mappings\" string", path)
	}
	return newLocalFile(path, "js_source_map", b), nil
}

// uploadSymbols declares, uploads and waits for one symbol file. The first file of a kind for a debug ID wins:
// when the API already holds the same file it waits for that one, and a different file is an error.
func uploadSymbols(ctx context.Context, env Env, c *apiClient, appID uuid.UUID, platform string, kind apiclient.SymbolFileKind, debugID string, m localFile,
	appVersion string) error {
	noun, idNoun := symbolNoun(kind), debugNoun(kind)
	params := &apiclient.GetSymbolFileParams{Kind: &kind}
	req := apiclient.CreateSymbolUploadRequest{Kind: kind, Platform: apiclient.Platform(platform), DebugId: &debugID, MapSha256: m.sha256,
		SizeBytes: int64(len(m.data))}
	if kind == apiclient.JsSourceMap {
		req.DebugId, req.BundleSha256 = nil, &debugID
	}
	if appVersion != "" {
		req.AppVersion = &appVersion
	}
	res, err := c.CreateSymbolUploadWithResponse(ctx, appID, req)
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	switch {
	case res.StatusCode() == http.StatusConflict:
		fmt.Fprintf(env.Stdout, "A %s for %s %s is already uploaded; the first %s for a %s wins.\n", noun, idNoun, debugID, noun, idNoun)
		got, err := c.GetSymbolFileWithResponse(ctx, appID, debugID, params)
		if err != nil {
			return fmt.Errorf("could not reach the API: %w", err)
		}
		if got.JSON200 == nil {
			return apiError(got.StatusCode(), got.Body)
		}
		if got.JSON200.Data.MapSha256 != m.sha256 {
			return fmt.Errorf("the uploaded %s (sha256 %s) is not this one (sha256 %s); a %s keeps its first one, so build again to upload a new one",
				noun, got.JSON200.Data.MapSha256, m.sha256, idNoun)
		}
	case res.JSON200 == nil:
		return symbolsAPIError(res.StatusCode(), res.Body)
	default:
		if err := put(ctx, env, res.JSON200.Data.Upload.Url, res.JSON200.Data.Upload.Headers, m.data); err != nil {
			return err
		}
		done, err := c.CompleteSymbolUploadWithResponse(ctx, appID, debugID, &apiclient.CompleteSymbolUploadParams{Kind: &kind})
		if err != nil {
			return fmt.Errorf("could not reach the API: %w", err)
		}
		if done.JSON200 == nil {
			return symbolsAPIError(done.StatusCode(), done.Body)
		}
	}
	for deadline := time.Now().Add(2 * time.Minute); ; {
		got, err := c.GetSymbolFileWithResponse(ctx, appID, debugID, params)
		if err != nil {
			return fmt.Errorf("could not reach the API: %w", err)
		}
		if got.JSON200 == nil {
			return apiError(got.StatusCode(), got.Body)
		}
		switch got.JSON200.Data.Status {
		case apiclient.SymbolFileStatusReady:
			fmt.Fprintf(env.Stdout, "%s ready for %s %s %s.\n", strings.ToUpper(noun[:1])+noun[1:], platform, idNoun, debugID)
			return nil
		case apiclient.SymbolFileStatusRejected, apiclient.SymbolFileStatusExpired:
			return fmt.Errorf("the %s was %s: %s", noun, got.JSON200.Data.Status, deref(got.JSON200.Data.RejectReason))
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the %s is still %s after 2 minutes; is the worker running?", noun, got.JSON200.Data.Status)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// errNoSymbolsScope marks a 403 on a symbols write, so `update create` can warn and go on.
var errNoSymbolsScope = errors.New("the API token lacks symbols:write, so the source map was not uploaded")

func symbolsAPIError(status int, body []byte) error {
	if status == http.StatusForbidden {
		return errNoSymbolsScope
	}
	return apiError(status, body)
}
