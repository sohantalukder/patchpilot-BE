package cli

import (
	"context"
	"fmt"

	"github.com/sohantalukder/patchpilot/internal/cli/apiclient"
	"github.com/sohantalukder/patchpilot/internal/fingerprint"
)

// release handles `release register`.
func release(ctx context.Context, args []string, env Env) error {
	if len(args) == 0 || args[0] != "register" {
		fmt.Fprint(env.Stderr, "usage: patchpilot release register --platform <android|ios> --version <v> --build <n> [--variant <name>] [--dir <path>]\n")
		return errUsage
	}
	fs := flags("release register", env)
	platform := fs.String("platform", "", "android or ios")
	version := fs.String("version", "", "the store version, e.g. 1.4.0")
	build := fs.String("build", "", "the store build number, e.g. 42")
	variant := fs.String("variant", "", "the build variant (default: release on Android, Release on iOS)")
	dir := fs.String("dir", env.WorkDir, "the React Native project root")
	if err := parse(fs, args[1:]); err != nil {
		return err
	}
	if err := required(fs, map[string]string{"platform": *platform, "version": *version, "build": *build}); err != nil {
		return err
	}
	if *variant == "" {
		*variant = defaultVariant[*platform]
	}
	project, err := loadProject(*dir)
	if err != nil {
		return err
	}
	in, err := fingerprint.Collect(*dir, *platform, *variant)
	if err != nil {
		return err
	}
	cfg, err := credentials(env)
	if err != nil {
		return err
	}
	c, err := client(env, cfg.APIURL, cfg.Token)
	if err != nil {
		return err
	}
	res, err := c.RegisterReleaseWithResponse(ctx, project.AppID, apiclient.RegisterReleaseRequest{
		Platform: apiclient.Platform(*platform), Version: *version, Build: *build,
		Runtime: apiclient.RuntimeInputs{
			Schema: apiclient.RuntimeInputsSchema(in.Schema), SdkProtocol: apiclient.RuntimeInputsSdkProtocol(in.SDKProtocol),
			Platform: apiclient.Platform(in.Platform), BuildVariant: in.BuildVariant, Framework: in.Framework,
			FrameworkVersion: in.FrameworkVersion, Engine: in.Engine, EngineVersion: in.EngineVersion,
			NewArchitecture: in.NewArchitecture, NativeModules: in.NativeModules, NativeLockDigest: in.NativeLockDigest,
			NativeSourceDigest: in.NativeSourceDigest, Abis: in.ABIs,
		},
	})
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if res.JSON201 == nil {
		return apiError(res.StatusCode(), res.Body)
	}
	runtime := "existing runtime"
	if res.JSON201.Data.NewRuntime {
		runtime = "new runtime"
	}
	r := res.JSON201.Data.Release
	fmt.Fprintf(env.Stdout, "Registered %s %s (build %s) for %s\nRuntime %s (%s)\n", r.Platform, r.Version, r.Build, project.AppSlug, r.Fingerprint, runtime)
	return nil
}
