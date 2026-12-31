package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/cli/apiclient"
)

const symbolsUsage = `usage:
  patchpilot symbols upload --platform <android|ios> --bundle <file> --map <file> [--app-version <v>] [--dir <path>]
                                                           upload a store build's JavaScript source map (needs symbols:write)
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
	appVersion := fs.String("app-version", "", "the store version, shown in the console")
	dir := fs.String("dir", env.WorkDir, "the React Native project root")
	if err := parse(fs, args); err != nil {
		return err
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
	return uploadSymbols(ctx, env, c, project.AppID, *platform, bundleSum, m, *appVersion)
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
	res, err := c.GetSymbolFileWithResponse(ctx, project.AppID, bundleSum)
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

// uploadSymbols declares, uploads and waits for one source map. The first map for a bundle wins: when the API
// already holds the same map it waits for that one, and a different map is an error.
func uploadSymbols(ctx context.Context, env Env, c *apiClient, appID uuid.UUID, platform, bundleSum string, m localFile, appVersion string) error {
	req := apiclient.CreateSymbolUploadRequest{Kind: apiclient.CreateSymbolUploadRequestKindJsSourceMap, Platform: apiclient.Platform(platform),
		BundleSha256: bundleSum, MapSha256: m.sha256, SizeBytes: int64(len(m.data))}
	if appVersion != "" {
		req.AppVersion = &appVersion
	}
	res, err := c.CreateSymbolUploadWithResponse(ctx, appID, req)
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	switch {
	case res.StatusCode() == http.StatusConflict:
		fmt.Fprintf(env.Stdout, "A source map for bundle %s is already uploaded; the first map for a bundle wins.\n", bundleSum)
		got, err := c.GetSymbolFileWithResponse(ctx, appID, bundleSum)
		if err != nil {
			return fmt.Errorf("could not reach the API: %w", err)
		}
		if got.JSON200 == nil {
			return apiError(got.StatusCode(), got.Body)
		}
		if got.JSON200.Data.MapSha256 != m.sha256 {
			return fmt.Errorf("the uploaded map (sha256 %s) is not this one (sha256 %s); a bundle keeps its first map, so rebuild the bundle to upload a new map",
				got.JSON200.Data.MapSha256, m.sha256)
		}
	case res.JSON200 == nil:
		return symbolsAPIError(res.StatusCode(), res.Body)
	default:
		if err := put(ctx, env, res.JSON200.Data.Upload.Url, res.JSON200.Data.Upload.Headers, m.data); err != nil {
			return err
		}
		done, err := c.CompleteSymbolUploadWithResponse(ctx, appID, bundleSum)
		if err != nil {
			return fmt.Errorf("could not reach the API: %w", err)
		}
		if done.JSON200 == nil {
			return symbolsAPIError(done.StatusCode(), done.Body)
		}
	}
	for deadline := time.Now().Add(2 * time.Minute); ; {
		got, err := c.GetSymbolFileWithResponse(ctx, appID, bundleSum)
		if err != nil {
			return fmt.Errorf("could not reach the API: %w", err)
		}
		if got.JSON200 == nil {
			return apiError(got.StatusCode(), got.Body)
		}
		switch got.JSON200.Data.Status {
		case apiclient.SymbolFileStatusReady:
			fmt.Fprintf(env.Stdout, "Source map ready for %s bundle %s.\n", platform, bundleSum)
			return nil
		case apiclient.SymbolFileStatusRejected, apiclient.SymbolFileStatusExpired:
			return fmt.Errorf("the source map was %s: %s", got.JSON200.Data.Status, deref(got.JSON200.Data.RejectReason))
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("the source map is still %s after 2 minutes; is the worker running?", got.JSON200.Data.Status)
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
