package cli

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/sohantalukder/patchpilot/internal/cli/apiclient"
	"github.com/sohantalukder/patchpilot/internal/storeapi/appstore"
)

// uploadIOS sends an .ipa to App Store Connect, waits for Apple to process
// it, and optionally adds it to a TestFlight group.
func uploadIOS(ctx context.Context, env Env, f uploadFlags) error {
	a, err := openAppStore(env, f.key)
	if err != nil {
		return err
	}
	s, err := openStoreSession(ctx, env, f.storeFlags)
	if err != nil {
		return err
	}
	appID, err := a.AppID(ctx, s.storeID)
	if err != nil {
		return fmt.Errorf("app store connect: %w", err)
	}
	file, size, err := openBuild(f.file)
	if err != nil {
		return err
	}
	defer file.Close()
	uploadID, err := a.UploadBuild(ctx, appstore.BuildUpload{AppID: appID, Version: f.version, BuildNumber: f.build,
		FileName: filepath.Base(f.file), File: file, Size: size}, progress(env, f.file))
	if err != nil {
		return fmt.Errorf("app store connect: %w", err)
	}
	fmt.Fprintf(env.Stderr, "Uploaded %s; waiting for Apple to process build %s (this can take a while).\n", f.file, f.build)
	b, err := a.WaitForBuild(ctx, uploadID)
	if err != nil {
		return fmt.Errorf("app store connect: %w", err)
	}
	fmt.Fprintf(env.Stdout, "Build %s %s is processed and ready for TestFlight.\n", f.version, f.build)
	rep := reportOf("upload", f.version, f.build, "testflight", apiclient.StoreReleaseStatusReady)
	rep.StoreBuildId = &b.ID
	s.report(ctx, rep)
	if f.group != "" {
		if err := a.AddToBetaGroup(ctx, appID, b.ID, f.group); err != nil {
			return fmt.Errorf("app store connect: %w", err)
		}
		fmt.Fprintf(env.Stdout, "Added to the TestFlight group %q.\n", f.group)
	}
	return nil
}

// storeSubmit attaches a processed build to its App Store version and
// submits it for review, optionally with a phased release that starts when
// the version goes live. Every iOS submission is a production step.
func storeSubmit(ctx context.Context, args []string, env Env) error {
	fs := flags("store submit", env)
	var f storeFlags
	f.register(fs, env, true)
	version := fs.String("version", "", "the App Store version, e.g. 1.2.0")
	build := fs.String("build", "", "the build number to submit, e.g. 45")
	phased := fs.Bool("phased", false, "release over Apple's 7-day phased release once approved")
	if err := parse(fs, args); err != nil {
		return err
	}
	if f.platform != "ios" {
		fmt.Fprintln(fs.Output(), "submit is for --platform ios; for Android use `patchpilot store promote`")
		return errUsage
	}
	if err := required(fs, map[string]string{"version": *version, "build": *build}); err != nil {
		return err
	}
	a, err := openAppStore(env, f.key)
	if err != nil {
		return err
	}
	s, err := openStoreSession(ctx, env, f)
	if err != nil {
		return err
	}
	appID, err := a.AppID(ctx, s.storeID)
	if err != nil {
		return fmt.Errorf("app store connect: %w", err)
	}
	b, err := a.FindBuild(ctx, appID, *version, *build)
	if err != nil {
		return fmt.Errorf("app store connect: %w", err)
	}
	in := apiclient.StoreActionInput{Op: "submit", AppVersion: version, Build: build}
	what := fmt.Sprintf("submit %s build %s for App Store review", *version, *build)
	if *phased {
		in.Phased = phased
		what += " with a phased release"
	}
	return s.approved(ctx, in, what, func() error {
		v, err := a.EnsureVersion(ctx, appID, *version)
		if err == nil {
			err = a.AttachBuild(ctx, v.ID, b.ID)
		}
		if err == nil && *phased {
			_, err = a.SetPhasedRelease(ctx, v.ID, appstore.PhasedInactive)
		}
		if err == nil {
			_, err = a.SubmitForReview(ctx, appID, v.ID)
		}
		if err != nil {
			return fmt.Errorf("app store connect: %w", err)
		}
		fmt.Fprintf(env.Stdout, "Submitted %s build %s for review.\n", *version, *build)
		rep := reportOf("submit", *version, *build, "app_store", apiclient.StoreReleaseStatusSubmitted)
		review := "WAITING_FOR_REVIEW"
		rep.ReviewState, rep.StoreBuildId = &review, &b.ID
		if *phased {
			inactive := apiclient.ReportStoreReleaseRequestPhasedState("inactive")
			rep.PhasedState = &inactive
		}
		s.report(ctx, rep)
		return nil
	})
}

// rolloutIOS pauses, resumes or completes a version's phased release.
func rolloutIOS(ctx context.Context, env Env, f storeFlags, version, op string) error {
	a, err := openAppStore(env, f.key)
	if err != nil {
		return err
	}
	s, err := openStoreSession(ctx, env, f)
	if err != nil {
		return err
	}
	appID, err := a.AppID(ctx, s.storeID)
	if err != nil {
		return fmt.Errorf("app store connect: %w", err)
	}
	v, err := findVersion(ctx, a, appID, version)
	if err != nil {
		return err
	}
	state, event, status := appstore.PhasedActive, "rollout", apiclient.StoreReleaseStatusInProgress
	switch op {
	case "halt":
		state, event, status = appstore.PhasedPaused, "halt", apiclient.StoreReleaseStatusHalted
	case "complete":
		state, event, status = appstore.PhasedComplete, "complete", apiclient.StoreReleaseStatusCompleted
	}
	in := apiclient.StoreActionInput{Op: apiclient.StoreActionInputOp(op), AppVersion: &version}
	what := fmt.Sprintf("set the phased release of %s to %s", version, state)
	return s.approved(ctx, in, what, func() error {
		ph, err := a.SetPhasedRelease(ctx, v.ID, state)
		if err != nil {
			return fmt.Errorf("app store connect: %w", err)
		}
		fmt.Fprintf(env.Stdout, "The phased release of %s is %s (day %d).\n", version, ph.State, ph.CurrentDayNumber)
		b, err := a.VersionBuild(ctx, v.ID)
		if err != nil || b == nil {
			fmt.Fprintf(env.Stderr, "warning: the store change went through, but PatchPilot did not record it: can't read the build of %s\n", version)
			return nil
		}
		rep := reportOf(event, version, b.BuildNumber, "app_store", status)
		phase := apiclient.ReportStoreReleaseRequestPhasedState(strings.ToLower(string(ph.State)))
		day := ph.CurrentDayNumber
		rep.PhasedState, rep.PhasedDay, rep.StoreBuildId = &phase, &day, &b.ID
		s.report(ctx, rep)
		return nil
	})
}

// findVersion finds an App Store version by its version string among Apple's 20 newest.
func findVersion(ctx context.Context, a *appstore.Client, appID, version string) (appstore.Version, error) {
	list, err := a.Versions(ctx, appID)
	if err != nil {
		return appstore.Version{}, fmt.Errorf("app store connect: %w", err)
	}
	for _, v := range list {
		if v.VersionString == version {
			return v, nil
		}
	}
	return appstore.Version{}, fmt.Errorf("no App Store version %s for this app in App Store Connect", version)
}
