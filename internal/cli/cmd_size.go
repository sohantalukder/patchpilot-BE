package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/sohantalukder/patchpilot/internal/buildsize"
	"github.com/sohantalukder/patchpilot/internal/cli/apiclient"
)

// monitorSize analyses an .apk, .aab or .ipa on this machine and uploads only its size summary (ADR-0055).
func monitorSize(ctx context.Context, args []string, env Env) error {
	fs := flags("monitor size", env)
	platform := fs.String("platform", "", "android or ios")
	appVersion := fs.String("app-version", "", "the store version, as the SDK reports it")
	appBuild := fs.String("app-build", "", "the build (versionCode or CFBundleVersion), as the SDK reports it")
	file := fs.String("file", "", "the .apk, .aab or .ipa to analyse")
	dir := fs.String("dir", env.WorkDir, "the project root")
	if err := parse(fs, args); err != nil {
		return err
	}
	if err := required(fs, map[string]string{"platform": *platform, "app-version": *appVersion, "app-build": *appBuild, "file": *file}); err != nil {
		return err
	}
	if *platform != "android" && *platform != "ios" {
		return fmt.Errorf("platform must be android or ios, not %q", *platform)
	}
	path := *file
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	s, err := buildsize.Analyze(f, info.Size(), filepath.Base(path))
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	parts := func(in []buildsize.Part) []apiclient.SizePart {
		out := make([]apiclient.SizePart, len(in))
		for i, p := range in {
			out[i] = apiclient.SizePart{Name: p.Name, Download: p.Download, Install: p.Install}
		}
		return out
	}
	project, c, err := projectClient(env, *dir)
	if err != nil {
		return err
	}
	res, err := c.PutBuildSizeWithResponse(ctx, project.AppID, apiclient.PutBuildSizeRequest{Platform: apiclient.Platform(*platform),
		AppVersion: *appVersion, AppBuild: *appBuild, Format: apiclient.PutBuildSizeRequestFormat(s.Format), Download: s.Download, Install: s.Install,
		Categories: parts(s.Categories), Files: parts(s.Files)})
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if res.JSON200 == nil {
		return apiError(res.StatusCode(), res.Body)
	}
	fmt.Fprintf(env.Stdout, "%s %s (%s): download %s, install %s.\n", *appVersion, *appBuild, *platform, mib(s.Download), mib(s.Install))
	return nil
}

func mib(n int64) string { return fmt.Sprintf("%.1f MB", float64(n)/1e6) }
