package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"

	"github.com/google/uuid"

	"github.com/sohantalukder/patchpilot/internal/cli/apiclient"
)

const storeUsage = `usage:
  patchpilot store upload --platform android --file app.aab --track <internal|alpha|beta|custom>
                          [--notes notes.txt] [--status completed|draft] [--version 1.2.0]
  patchpilot store upload --platform ios --file app.ipa --version 1.2.0 --build 45 [--testflight-group <name>]
  patchpilot store promote --platform android --to <production|track> --version-code <n>
                           [--rollout <percent>] [--priority 0-5] [--notes notes.txt]
  patchpilot store submit --platform ios --version 1.2.0 --build 45 [--phased]
  patchpilot store rollout --platform android [--track production] (--percent <n> | --pause | --resume | --complete)
  patchpilot store rollout --platform ios --version 1.2.0 (--pause | --resume | --complete)
  patchpilot store status [--platform android|ios]
  patchpilot store connect|disconnect --platform android|ios

  The key stays on this machine and is never saved or printed:
    Android: --key service-account.json, or PATCHPILOT_PLAY_KEY_FILE
    iOS:     --key AuthKey.p8 --key-id <id> --issuer-id <id>, or PATCHPILOT_ASC_KEY_FILE,
             PATCHPILOT_ASC_KEY_ID and PATCHPILOT_ASC_ISSUER_ID
  A production step (Play's production track, any iOS submit or phased release change) asks
  PatchPilot first. If it needs a second member's approval, the command prints the request and
  exits with code 3; once it is approved in the console, run the same command with --request <id>.
  Each command takes [--dir <path>]; add --help to one for its flags.
`

// errApprovalPending means a production step is waiting for a second member; the exit code is 3.
var errApprovalPending = errors.New("waiting for approval")

// store handles the store release commands (ADR-0031): the CLI calls Google
// Play and App Store Connect with the customer's own key and reports to PatchPilot.
func store(ctx context.Context, args []string, env Env) error {
	if len(args) == 0 {
		fmt.Fprint(env.Stderr, storeUsage)
		return errUsage
	}
	commands := map[string]func(context.Context, []string, Env) error{
		"upload": storeUpload, "promote": storePromote, "submit": storeSubmit, "rollout": storeRollout,
		"status": storeStatus, "connect": storeConnect, "disconnect": storeConnect,
	}
	cmd, ok := commands[args[0]]
	if !ok {
		fmt.Fprint(env.Stderr, storeUsage)
		return errUsage
	}
	return cmd(ctx, args[1:], env)
}

// storeFlags are the flags every store command shares.
type storeFlags struct {
	dir, platform, request string
	key                    storeKey
}

func (f *storeFlags) register(fs *flag.FlagSet, env Env, withRequest bool) {
	fs.StringVar(&f.dir, "dir", env.WorkDir, "the project root")
	fs.StringVar(&f.platform, "platform", "", "android or ios")
	f.key.register(fs)
	if withRequest {
		fs.StringVar(&f.request, "request", "", "run an approved production request (its ID)")
	}
}

// checkPlatform reports a missing or unknown --platform as a usage error.
func (f *storeFlags) checkPlatform(fs *flag.FlagSet) error {
	if err := required(fs, map[string]string{"platform": f.platform}); err != nil {
		return err
	}
	if f.platform != "android" && f.platform != "ios" {
		fmt.Fprintln(fs.Output(), "--platform must be android or ios")
		return errUsage
	}
	return nil
}

// storeSession is one command's link to PatchPilot and the app's store ID.
type storeSession struct {
	env      Env
	c        *apiClient
	appID    uuid.UUID
	platform string
	// storeID is the Android application ID or the iOS bundle ID.
	storeID string
	request string
}

func openStoreSession(ctx context.Context, env Env, f storeFlags) (*storeSession, error) {
	project, c, err := projectClient(env, f.dir)
	if err != nil {
		return nil, err
	}
	res, err := c.GetAppWithResponse(ctx, project.AppID)
	if err != nil {
		return nil, fmt.Errorf("could not reach the API: %w", err)
	}
	if res.JSON200 == nil {
		return nil, apiError(res.StatusCode(), res.Body)
	}
	id := res.JSON200.Data.Platforms.Android
	if f.platform == "ios" {
		id = res.JSON200.Data.Platforms.Ios
	}
	if deref(id) == "" {
		return nil, fmt.Errorf("the app has no %s store ID in PatchPilot; add the platform to the app in the console first", f.platform)
	}
	return &storeSession{env: env, c: c, appID: project.AppID, platform: f.platform, storeID: *id, request: f.request}, nil
}

// report records a store change in PatchPilot. The store change already
// happened, so a failure here is only a warning.
func (s *storeSession) report(ctx context.Context, r apiclient.ReportStoreReleaseRequest) {
	r.Platform = apiclient.Platform(s.platform)
	res, err := s.c.ReportStoreReleaseWithResponse(ctx, s.appID, r)
	if err == nil && res.JSON201 == nil {
		err = apiError(res.StatusCode(), res.Body)
	}
	if err != nil {
		fmt.Fprintf(s.env.Stderr, "warning: the store change went through, but PatchPilot did not record it: %v\n", err)
		return
	}
	fmt.Fprintf(s.env.Stdout, "Recorded in PatchPilot: %s %s (build %s) on %s is %s.\n", r.Platform, r.Version, r.Build, r.Track, r.Status)
}

// knownVersion is the version PatchPilot has for an Android build, or the build itself.
func (s *storeSession) knownVersion(ctx context.Context, build string) string {
	res, err := s.c.ListStoreReleasesWithResponse(ctx, s.appID)
	if err == nil && res.JSON200 != nil {
		for _, r := range res.JSON200.Data.Releases {
			if string(r.Platform) == s.platform && r.Build == build && r.Version != build {
				return r.Version
			}
		}
	}
	return build
}

// progress prints upload progress on stderr.
func progress(env Env, name string) func(sent, total int64) {
	return func(sent, total int64) {
		fmt.Fprintf(env.Stderr, "Uploading %s: %d of %d bytes (%d%%)\n", name, sent, total, sent*100/max(total, 1))
	}
}

// storeConnect explains where store keys are saved: connecting is a console
// action (customer.v1.Store ConnectStore), with no REST endpoint for API tokens.
func storeConnect(_ context.Context, args []string, env Env) error {
	fs := flags("store connect", env)
	var f storeFlags
	f.register(fs, env, false)
	if err := parse(fs, args); err != nil {
		return err
	}
	fmt.Fprint(env.Stderr, `Saving or removing a store key in PatchPilot is done in the console, on the app's Store page,
by a member who can connect stores. API tokens can't do it, so a CI token never handles a saved key.
The store commands don't need a saved key: they read yours from --key or the environment.
`)
	return errors.New("not available from the CLI")
}
