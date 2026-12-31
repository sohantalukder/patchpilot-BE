package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/sohantalukder/patchpilot/internal/cli/apiclient"
	"github.com/sohantalukder/patchpilot/internal/fingerprint"
	"github.com/sohantalukder/patchpilot/internal/signing"
)

const updateUsage = `usage:
  patchpilot update create --platform <android|ios> --bundle <file.hbc> [--assets <dir>] [--key <content key>]
                           [--variant <name>] [--dir <path>]
  patchpilot update sign <update id> --key <content key> [--dir <path>]
`

// update handles `update create` and `update sign` (ADR-0013, ADR-0014).
func update(ctx context.Context, args []string, env Env) error {
	if len(args) > 0 && args[0] == "create" {
		return updateCreate(ctx, args[1:], env)
	}
	if len(args) > 1 && args[0] == "sign" {
		return updateSign(ctx, args[1], args[2:], env)
	}
	fmt.Fprint(env.Stderr, updateUsage)
	return errUsage
}

// localFile is one file of an update on this machine.
type localFile struct {
	path, kind, sha256 string
	data               []byte
}

func updateCreate(ctx context.Context, args []string, env Env) error {
	flg := flags("update create", env)
	platform := flg.String("platform", "", "android or ios")
	bundle := flg.String("bundle", "", "the Hermes bytecode bundle")
	assets := flg.String("assets", "", "a directory of assets, uploaded with paths relative to it")
	keyFile := flg.String("key", "", "sign the draft with this content key")
	variant := flg.String("variant", "", "the build variant (default: release on Android, Release on iOS)")
	dir := flg.String("dir", env.WorkDir, "the React Native project root")
	if err := parse(flg, args); err != nil {
		return err
	}
	if err := required(flg, map[string]string{"platform": *platform, "bundle": *bundle}); err != nil {
		return err
	}
	if *variant == "" {
		*variant = defaultVariant[*platform]
	}
	files, err := collectFiles(*bundle, *assets)
	if err != nil {
		return err
	}
	project, c, err := projectClient(env, *dir)
	if err != nil {
		return err
	}
	runtimeID, err := findRuntime(ctx, c, project.AppID, *dir, *platform, *variant)
	if err != nil {
		return err
	}
	req := apiclient.DraftUpdateRequest{Platform: apiclient.Platform(*platform), RuntimeId: runtimeID, Format: apiclient.DraftUpdateRequestFormatRnHermesBundleV1}
	for _, f := range files {
		id, err := uploadArtifact(ctx, env, c, project.AppID, f)
		if err != nil {
			return fmt.Errorf("%s: %w", f.path, err)
		}
		req.Files = append(req.Files, struct {
			ArtifactId openapi_types.UUID `json:"artifactId"`
			Path       string             `json:"path"`
		}{ArtifactId: id, Path: f.path})
	}
	res, err := c.DraftUpdateWithResponse(ctx, project.AppID, req)
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if res.JSON201 == nil {
		return apiError(res.StatusCode(), res.Body)
	}
	u := res.JSON201
	payload, err := base64.StdEncoding.DecodeString(deref(u.Data.Payload))
	if err != nil {
		return errors.New("the API returned a draft without a payload")
	}
	if err := checkDraft(payload, project.AppID.String(), *platform, runtimeID.String(), files); err != nil {
		return fmt.Errorf("the draft does not match what was uploaded, so it was not signed: %w", err)
	}
	fmt.Fprintf(env.Stdout, "Drafted update %s: %d files for runtime %s (manifest sha256 %s)\n", u.Data.Id, len(files), runtimeID, u.Data.PayloadSha256)
	uploadBundleMap(ctx, env, c, project.AppID, *platform, *bundle, files[0].sha256)
	if *keyFile == "" {
		fmt.Fprintf(env.Stdout, "Sign it with: patchpilot update sign %s --key <content key>\n", u.Data.Id)
		return nil
	}
	return submitSignature(ctx, env, c, project.AppID, u.Data.Id, payload, *keyFile)
}

func updateSign(ctx context.Context, id string, args []string, env Env) error {
	flg := flags("update sign", env)
	keyFile := flg.String("key", "", "the content key to sign with")
	dir := flg.String("dir", env.WorkDir, "the React Native project root")
	if err := parse(flg, args); err != nil {
		return err
	}
	if err := required(flg, map[string]string{"key": *keyFile}); err != nil {
		return err
	}
	updateID, err := uuid.Parse(id)
	if err != nil {
		return fmt.Errorf("%q is not an update ID", id)
	}
	project, c, err := projectClient(env, *dir)
	if err != nil {
		return err
	}
	res, err := c.GetUpdateWithResponse(ctx, project.AppID, updateID)
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if res.JSON200 == nil {
		return apiError(res.StatusCode(), res.Body)
	}
	payload, err := base64.StdEncoding.DecodeString(deref(res.JSON200.Data.Payload))
	if err != nil {
		return errors.New("the API returned an update without a payload")
	}
	m, err := signing.ParseManifest(payload)
	if err != nil {
		return fmt.Errorf("refusing to sign: %w", err)
	}
	if m.AppID != project.AppID.String() || m.UpdateID != updateID.String() {
		return errors.New("refusing to sign: the manifest is for another app or update")
	}
	fmt.Fprintf(env.Stdout, "Signing update %s: %s, runtime %s, entry %s, %d files\n", m.UpdateID, m.Platform, m.RuntimeID, m.Entry, len(m.Artifacts))
	return submitSignature(ctx, env, c, project.AppID, updateID, payload, *keyFile)
}

// uploadBundleMap uploads the source map `patchpilot bundle` wrote next to the bundle (<bundle>.map) under the
// bundle's SHA-256 (plan §5.4). Any failure is a warning: the update ships either way, with unreadable stacks.
func uploadBundleMap(ctx context.Context, env Env, c *apiClient, appID uuid.UUID, platform, bundle, bundleSum string) {
	path := bundle + ".map"
	if _, err := os.Stat(path); err != nil {
		fmt.Fprintf(env.Stderr, "warning: no source map at %s, so this update's stack traces stay unreadable; build with patchpilot bundle\n", path)
		return
	}
	m, err := readSourceMap(path)
	if err == nil {
		err = uploadSymbols(ctx, env, c, appID, platform, apiclient.JsSourceMap, bundleSum, m, "")
	}
	if err != nil {
		fmt.Fprintf(env.Stderr, "warning: %v; the update still ships, but its stack traces stay unreadable\n", err)
	}
}

// submitSignature signs payload locally and sends only the envelope.
func submitSignature(ctx context.Context, env Env, c *apiClient, appID, updateID uuid.UUID, payload []byte, keyFile string) error {
	key, err := readPrivateKey(keyFile)
	if err != nil {
		return err
	}
	e := signing.NewEnvelope(signing.ContentType, payload)
	if err := e.Sign(key); err != nil {
		return err
	}
	body, err := json.Marshal(e)
	if err != nil {
		return err
	}
	res, err := c.SignUpdateWithBodyWithResponse(ctx, appID, updateID, "application/json", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if res.JSON200 == nil {
		return apiError(res.StatusCode(), res.Body)
	}
	fmt.Fprintf(env.Stdout, "Signed update %s (verified against root v%d).\n", updateID, deref(res.JSON200.Data.RootVersion))
	return nil
}

// collectFiles reads the bundle and every regular file under the assets
// directory. Symlinks are refused rather than followed.
func collectFiles(bundle, assets string) ([]localFile, error) {
	data, err := os.ReadFile(bundle)
	if err != nil {
		return nil, err
	}
	files := []localFile{newLocalFile(filepath.Base(bundle), "hermes_bundle", data)}
	if assets == "" {
		return files, nil
	}
	err = filepath.WalkDir(assets, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%s is a symlink; copy the file instead", p)
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(assets, p)
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		files = append(files, newLocalFile(filepath.ToSlash(rel), "asset", b))
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		if err := signing.CheckPath(f.path); err != nil {
			return nil, err
		}
	}
	return files, nil
}

func newLocalFile(path, kind string, data []byte) localFile {
	sum := sha256.Sum256(data)
	return localFile{path: path, kind: kind, sha256: hex.EncodeToString(sum[:]), data: data}
}

// findRuntime computes this build's fingerprint and finds its registered runtime.
func findRuntime(ctx context.Context, c *apiClient, appID uuid.UUID, dir, platform, variant string) (uuid.UUID, error) {
	in, err := fingerprint.Collect(dir, platform, variant)
	if err != nil {
		return uuid.Nil, err
	}
	fp := fingerprint.Of(in)
	res, err := c.ListRuntimesWithResponse(ctx, appID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("could not reach the API: %w", err)
	}
	if res.JSON200 == nil {
		return uuid.Nil, apiError(res.StatusCode(), res.Body)
	}
	for _, r := range res.JSON200.Data.Runtimes {
		if r.Fingerprint == fp && string(r.Platform) == platform {
			return r.Id, nil
		}
	}
	return uuid.Nil, fmt.Errorf("no registered %s runtime has fingerprint %s; register the store build first (patchpilot release register)", platform, fp)
}

// uploadArtifact declares, uploads and waits for verification of one file.
func uploadArtifact(ctx context.Context, env Env, c *apiClient, appID uuid.UUID, f localFile) (uuid.UUID, error) {
	res, err := c.CreateArtifactUploadWithResponse(ctx, appID, apiclient.CreateArtifactUploadRequest{
		Kind: apiclient.ArtifactKind(f.kind), Sha256: f.sha256, SizeBytes: int64(len(f.data)),
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("could not reach the API: %w", err)
	}
	if res.JSON200 == nil {
		return uuid.Nil, apiError(res.StatusCode(), res.Body)
	}
	id := res.JSON200.Data.Artifact.Id
	if up := res.JSON200.Data.Upload; up != nil {
		if err := put(ctx, env, up.Url, up.Headers, f.data); err != nil {
			return uuid.Nil, err
		}
		done, err := c.CompleteArtifactUploadWithResponse(ctx, appID, id)
		if err != nil {
			return uuid.Nil, fmt.Errorf("could not reach the API: %w", err)
		}
		if done.JSON200 == nil {
			return uuid.Nil, apiError(done.StatusCode(), done.Body)
		}
	}
	for deadline := time.Now().Add(2 * time.Minute); ; {
		a, err := c.GetArtifactWithResponse(ctx, appID, id)
		if err != nil {
			return uuid.Nil, fmt.Errorf("could not reach the API: %w", err)
		}
		if a.JSON200 == nil {
			return uuid.Nil, apiError(a.StatusCode(), a.Body)
		}
		switch a.JSON200.Data.Status {
		case apiclient.ArtifactStatusVerified:
			return id, nil
		case apiclient.ArtifactStatusRejected:
			return uuid.Nil, fmt.Errorf("rejected: %s", deref(a.JSON200.Data.RejectReason))
		}
		if time.Now().After(deadline) {
			return uuid.Nil, fmt.Errorf("still %s after 2 minutes; is the worker running?", a.JSON200.Data.Status)
		}
		select {
		case <-ctx.Done():
			return uuid.Nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// put uploads data to a presigned URL with the headers the API signed: https, or plain http to loopback only.
func put(ctx context.Context, env Env, rawURL string, headers map[string]string, data []byte) error {
	u, err := url.Parse(rawURL)
	if err != nil || u.User != nil || !(u.Scheme == "https" || (u.Scheme == "http" && isLoopback(u.Hostname()))) {
		return errors.New("the API returned an upload URL that is not https; refusing to upload")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, rawURL, bytes.NewReader(data))
	if err != nil {
		return err
	}
	for k, v := range headers {
		// net/http sends Content-Length from the body, never from the header map.
		if http.CanonicalHeaderKey(k) == "Content-Length" {
			if v != strconv.Itoa(len(data)) {
				return fmt.Errorf("the API signed the upload for %s bytes, the file has %d", v, len(data))
			}
			continue
		}
		req.Header.Set(k, v)
	}
	res, err := env.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("upload: %w", err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("upload refused by storage (%d)", res.StatusCode)
	}
	return nil
}

// checkDraft compares the server-built manifest with the local files and
// target before anything is signed.
func checkDraft(payload []byte, appID, platform, runtimeID string, files []localFile) error {
	m, err := signing.ParseManifest(payload)
	if err != nil {
		return err
	}
	if err := m.CheckTarget(appID, platform, runtimeID); err != nil {
		return err
	}
	if len(m.Artifacts) != len(files) {
		return fmt.Errorf("manifest lists %d files, %d were uploaded", len(m.Artifacts), len(files))
	}
	byPath := map[string]localFile{}
	for _, f := range files {
		byPath[f.path] = f
	}
	for _, a := range m.Artifacts {
		f, ok := byPath[a.Path]
		if !ok {
			return fmt.Errorf("manifest lists %q, which was not uploaded", a.Path)
		}
		if err := a.CheckBytes(f.data); err != nil {
			return err
		}
	}
	return nil
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}
