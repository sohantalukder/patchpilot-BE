package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/sohantalukder/patchpilot/internal/cli/apiclient"
)

const monitorUsage = `usage:
  patchpilot monitor embed --platform <android|ios> --ingest-url <url> [--channel production]
                           [--allow-screenshot] [--allow-video] [--allow-taps] [--out <file>] [--dir <path>]
                                                           write PatchPilotMonitor.embedded.json for a store build
  patchpilot monitor packages --platform <android|ios> --app-version <v> --app-build <b> --lockfile <file>... [--dir <path>]
                                                           upload the packages of one build from its pubspec.lock,
                                                           package-lock.json, yarn.lock or Podfile.lock (needs symbols:write)
  patchpilot monitor commits --platform <android|ios> --app-version <v> --app-build <b> [--since <ref>] [--dir <path>]
                                                           upload the commits of one build from git, since the previous
                                                           tag by default (needs symbols:write); author emails are never sent
  patchpilot monitor size --platform <android|ios> --app-version <v> --app-build <b> --file <app.apk|app.aab|App.ipa> [--dir <path>]
                                                           analyse a build on this machine and upload only its size
                                                           summary (needs symbols:write)
`

// monitorEmbeddedFile is PatchPilotMonitor.embedded.json, what the monitor SDKs read at start (monitor-v1, "Device SDK").
type monitorEmbeddedFile struct {
	Format         int            `json:"format"`
	IngestURL      string         `json:"ingestUrl"`
	OrganizationID string         `json:"organizationId"`
	AppID          string         `json:"appId"`
	Platform       string         `json:"platform"`
	Channel        string         `json:"channel"`
	Capture        monitorCapture `json:"capture"`
}

type monitorCapture struct {
	Screenshot bool `json:"screenshot"`
	Video      bool `json:"video"`
	Taps       bool `json:"taps"`
}

// monitor handles the app monitoring commands (ADR-0036).
func monitor(ctx context.Context, args []string, env Env) error {
	switch {
	case len(args) > 0 && args[0] == "embed":
		return monitorEmbed(ctx, args[1:], env)
	case len(args) > 0 && args[0] == "packages":
		return monitorPackages(ctx, args[1:], env)
	case len(args) > 0 && args[0] == "commits":
		return monitorCommits(ctx, args[1:], env)
	case len(args) > 0 && args[0] == "size":
		return monitorSize(ctx, args[1:], env)
	}
	fmt.Fprint(env.Stderr, monitorUsage)
	return errUsage
}

// monitorPackages uploads the packages one build was made with, read from its lockfiles (ADR-0042 §6).
func monitorPackages(ctx context.Context, args []string, env Env) error {
	fs := flags("monitor packages", env)
	platform := fs.String("platform", "", "android or ios")
	appVersion := fs.String("app-version", "", "the store version, as the SDK reports it")
	appBuild := fs.String("app-build", "", "the build (versionCode or CFBundleVersion), as the SDK reports it")
	var lockfiles listFlag
	fs.Var(&lockfiles, "lockfile", "a pubspec.lock, package-lock.json, yarn.lock or Podfile.lock; repeat for more")
	dir := fs.String("dir", env.WorkDir, "the project root")
	if err := parse(fs, args); err != nil {
		return err
	}
	if err := required(fs, map[string]string{"platform": *platform, "app-version": *appVersion, "app-build": *appBuild}); err != nil {
		return err
	}
	if *platform != "android" && *platform != "ios" {
		return fmt.Errorf("platform must be android or ios, not %q", *platform)
	}
	if len(lockfiles) == 0 {
		return errors.New("give at least one --lockfile: pubspec.lock, package-lock.json, yarn.lock or Podfile.lock")
	}
	var all []apiclient.BuildPackage
	for _, path := range lockfiles {
		list, err := readLockfile(path)
		if err != nil {
			return err
		}
		all = append(all, list...)
	}
	project, c, err := projectClient(env, *dir)
	if err != nil {
		return err
	}
	res, err := c.PutBuildPackagesWithResponse(ctx, project.AppID, apiclient.PutBuildPackagesRequest{Platform: apiclient.Platform(*platform),
		AppVersion: *appVersion, AppBuild: *appBuild, Packages: all})
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if res.JSON200 == nil {
		return apiError(res.StatusCode(), res.Body)
	}
	fmt.Fprintf(env.Stdout, "Uploaded %d packages for %s %s (%s).\n", res.JSON200.Packages, *appVersion, *appBuild, *platform)
	return nil
}

// monitorEmbed writes the monitor SDKs' embedded file for one store build. The capture flags say what the build
// allows; the console setting, consent and the app's own start call must allow it too.
func monitorEmbed(ctx context.Context, args []string, env Env) error {
	fs := flags("monitor embed", env)
	platform := fs.String("platform", "", "android or ios")
	ingest := fs.String("ingest-url", "", "the ingest API devices send to, e.g. https://ingest.example.com")
	channel := fs.String("channel", "production", "the channel this build reports")
	screenshot := fs.Bool("allow-screenshot", false, "let this build capture a screenshot with an error")
	video := fs.Bool("allow-video", false, "let this build keep a short masked video before an error")
	taps := fs.Bool("allow-taps", false, "let this build record tap steps")
	dir := fs.String("dir", env.WorkDir, "the project root")
	out := fs.String("out", "", "where to write the file (default patchpilot/<platform>/PatchPilotMonitor.embedded.json in --dir)")
	if err := parse(fs, args); err != nil {
		return err
	}
	if err := required(fs, map[string]string{"platform": *platform, "ingest-url": *ingest}); err != nil {
		return err
	}
	if *platform != "android" && *platform != "ios" {
		return fmt.Errorf("platform must be android or ios, not %q", *platform)
	}
	if !channelPattern.MatchString(*channel) {
		return fmt.Errorf("channel %q must be 1 to 39 lowercase letters, digits or '-'", *channel)
	}
	if err := checkOrigin("ingest-url", *ingest); err != nil {
		return err
	}
	if *out == "" {
		*out = filepath.Join(*dir, "patchpilot", *platform, "PatchPilotMonitor.embedded.json")
	}
	project, c, err := projectClient(env, *dir)
	if err != nil {
		return err
	}
	tok, err := c.GetTokenWithResponse(ctx)
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if tok.JSON200 == nil {
		return apiError(tok.StatusCode(), tok.Body)
	}
	f := monitorEmbeddedFile{Format: 1, IngestURL: *ingest, OrganizationID: tok.JSON200.Data.OrganizationId.String(),
		AppID: project.AppID.String(), Platform: *platform, Channel: *channel,
		Capture: monitorCapture{Screenshot: *screenshot, Video: *video, Taps: *taps}}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(*out, append(b, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "Wrote %s (%s, channel %s). Add it to the app: Android assets, or the iOS app target's resources.\n", *out, *platform, *channel)
	return nil
}
