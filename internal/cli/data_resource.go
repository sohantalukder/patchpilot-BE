package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/cli/apiclient"
	"github.com/sohantalukder/patchpilot/internal/signing"
)

// resourceTypes maps file extensions to data resource content types.
var resourceTypes = map[string]string{
	".json": "application/json", ".txt": "text/plain", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg",
	".webp": "image/webp", ".svg": "image/svg+xml",
}

func dataResourceAdd(ctx context.Context, path string, args []string, env Env) error {
	fs := flags("data resource add", env)
	dir := fs.String("dir", env.WorkDir, "the project root")
	typ := fs.String("type", "", "the content type (default: from the file extension)")
	if err := parse(fs, args); err != nil {
		return err
	}
	if err := signing.CheckResourceName(filepath.Base(path)); err != nil {
		return fmt.Errorf("refusing to upload: %w", err)
	}
	if *typ == "" {
		*typ = resourceTypes[strings.ToLower(filepath.Ext(path))]
		if *typ == "" {
			return fmt.Errorf("can't tell the content type of %s; pass --type (one of %v)", path, signing.ResourceContentTypes)
		}
	}
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	if st.Size() < 1 || st.Size() > signing.MaxResourceBytes {
		return fmt.Errorf("a data resource is 1 to %d bytes", signing.MaxResourceBytes)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if isScreenFile(path) {
		if err := checkScreenFile(path, b, 1); err != nil {
			return fmt.Errorf("refusing to upload: %w", err)
		}
	}
	f := newLocalFile(filepath.Base(path), "data_resource", b)
	project, c, err := projectClient(env, *dir)
	if err != nil {
		return err
	}
	a, err := uploadResource(ctx, env, c, project.AppID, f, *typ)
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	fmt.Fprintf(env.Stdout, "Resource %s (%s, %d bytes) is verified.\nUse it in data.json: {\"path\": %q, \"artifactId\": %q}\n", a, *typ, len(b), f.path, a.String())
	return nil
}

// uploadResource declares, uploads and waits for the worker's check of one data resource.
func uploadResource(ctx context.Context, env Env, c *apiClient, appID uuid.UUID, f localFile, contentType string) (uuid.UUID, error) {
	res, err := c.CreateDataResourceUploadWithResponse(ctx, appID, apiclient.CreateDataResourceUploadRequest{
		FileName: f.path, ContentType: apiclient.DataResourceContentType(contentType), Sha256: f.sha256, SizeBytes: int64(len(f.data)),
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
		done, err := c.CompleteDataResourceUploadWithResponse(ctx, appID, id)
		if err != nil {
			return uuid.Nil, fmt.Errorf("could not reach the API: %w", err)
		}
		if done.JSON200 == nil {
			return uuid.Nil, apiError(done.StatusCode(), done.Body)
		}
	}
	for deadline := time.Now().Add(2 * time.Minute); ; {
		list, err := c.ListDataResourcesWithResponse(ctx, appID)
		if err != nil {
			return uuid.Nil, fmt.Errorf("could not reach the API: %w", err)
		}
		if list.JSON200 == nil {
			return uuid.Nil, apiError(list.StatusCode(), list.Body)
		}
		status := apiclient.ArtifactStatus("missing")
		for _, a := range list.JSON200.Data.Resources {
			if a.Id != id {
				continue
			}
			status = a.Status
			if status == apiclient.ArtifactStatusRejected {
				return uuid.Nil, fmt.Errorf("rejected: %s", deref(a.RejectReason))
			}
		}
		if status == apiclient.ArtifactStatusVerified {
			return id, nil
		}
		if time.Now().After(deadline) {
			return uuid.Nil, fmt.Errorf("still %s after 2 minutes; is the worker running?", status)
		}
		select {
		case <-ctx.Done():
			return uuid.Nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}
