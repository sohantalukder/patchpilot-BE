package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/sohantalukder/patchpilot/internal/cli/apiclient"
	"github.com/sohantalukder/patchpilot/internal/fingerprint"
)

// defaultVariant is the store build configuration per platform.
var defaultVariant = map[string]string{fingerprint.Android: "release", fingerprint.IOS: "Release"}

// doctor checks credentials, the token's scopes, the project link and each
// platform's runtime fingerprint, printing one line per check.
func doctor(ctx context.Context, args []string, env Env) error {
	fs := flags("doctor", env)
	dir := fs.String("dir", env.WorkDir, "the React Native project root")
	if err := parse(fs, args); err != nil {
		return err
	}
	failed := false
	report := func(err error, ok string) bool {
		if err != nil {
			failed = true
			fmt.Fprintf(env.Stdout, "✗ %v\n", err)
			return false
		}
		fmt.Fprintf(env.Stdout, "✓ %s\n", ok)
		return true
	}

	cfg, err := credentials(env)
	if !report(err, "credentials for "+cfg.APIURL+" (token "+mask(cfg.Token)+")") {
		return errors.New("doctor found problems")
	}
	c, err := client(env, cfg.APIURL, cfg.Token)
	if err != nil {
		return err
	}
	tok, err := c.GetTokenWithResponse(ctx)
	if err == nil && tok.JSON200 == nil {
		err = apiError(tok.StatusCode(), tok.Body)
	}
	if !report(err, "token accepted") {
		return errors.New("doctor found problems")
	}
	for _, scope := range []string{"apps:read", "releases:write"} {
		has := slices.ContainsFunc(tok.JSON200.Data.Scopes, func(s apiclient.TokenInfoScopes) bool { return string(s) == scope })
		var missing error
		if !has {
			missing = fmt.Errorf("token lacks the %s scope", scope)
		}
		report(missing, "token has "+scope)
	}

	project, err := loadProject(*dir)
	if !report(err, "project linked ("+projectFile+")") {
		return errors.New("doctor found problems")
	}
	app, err := c.GetAppWithResponse(ctx, project.AppID)
	if err == nil && app.JSON200 == nil {
		err = apiError(app.StatusCode(), app.Body)
	}
	if !report(err, "app "+project.AppSlug+" found") {
		return errors.New("doctor found problems")
	}
	platforms := map[string]*string{fingerprint.Android: app.JSON200.Data.Platforms.Android, fingerprint.IOS: app.JSON200.Data.Platforms.Ios}
	for _, platform := range []string{fingerprint.Android, fingerprint.IOS} {
		if platforms[platform] == nil {
			continue
		}
		in, err := fingerprint.Collect(*dir, platform, defaultVariant[platform])
		if err != nil {
			report(fmt.Errorf("%s: %v", platform, err), "")
			continue
		}
		report(nil, fmt.Sprintf("%s runtime %s (React Native %s, Hermes %s, %d native modules)",
			platform, fingerprint.Of(in), in.FrameworkVersion, in.EngineVersion, len(in.NativeModules)))
	}
	if failed {
		return errors.New("doctor found problems")
	}
	return nil
}
