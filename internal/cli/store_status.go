package cli

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/sohantalukder/patchpilot/internal/cli/apiclient"
	"github.com/sohantalukder/patchpilot/internal/storeapi/play"
)

// storeStatus prints what PatchPilot recorded and, when a store key is on
// this machine, what the store says now. A missing key is never an error.
func storeStatus(ctx context.Context, args []string, env Env) error {
	fs := flags("store status", env)
	var f storeFlags
	f.register(fs, env, false)
	if err := parse(fs, args); err != nil {
		return err
	}
	platforms := []string{"android", "ios"}
	if f.platform != "" {
		if err := f.checkPlatform(fs); err != nil {
			return err
		}
		platforms = []string{f.platform}
	}
	project, c, err := projectClient(env, f.dir)
	if err != nil {
		return err
	}
	res, err := c.ListStoreReleasesWithResponse(ctx, project.AppID)
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if res.JSON200 == nil {
		return apiError(res.StatusCode(), res.Body)
	}
	printRecorded(env, res.JSON200.Data.Releases, platforms)
	for _, p := range platforms {
		f.platform = p
		if err := printLive(ctx, env, f); err != nil {
			fmt.Fprintf(env.Stderr, "warning: can't read the live %s state: %v\n", p, err)
		}
	}
	return nil
}

func printRecorded(env Env, list []apiclient.StoreRelease, platforms []string) {
	fmt.Fprintln(env.Stdout, "Recorded in PatchPilot:")
	tw := tabwriter.NewWriter(env.Stdout, 2, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "  PLATFORM\tTRACK\tVERSION\tBUILD\tSTATUS\tDETAIL\tSOURCE\tUPDATED")
	n := 0
	for _, r := range list {
		if !slices.Contains(platforms, string(r.Platform)) {
			continue
		}
		n++
		var detail []string
		if r.RolloutFraction != nil {
			detail = append(detail, percent(play.Release{Status: play.StatusInProgress, UserFraction: *r.RolloutFraction}))
		}
		if r.PhasedState != nil {
			detail = append(detail, fmt.Sprintf("phased %s day %d", *r.PhasedState, deref(r.PhasedDay)))
		}
		if r.ReviewState != nil {
			detail = append(detail, *r.ReviewState)
		}
		if r.InAppUpdatePriority != nil {
			detail = append(detail, fmt.Sprintf("priority %d", *r.InAppUpdatePriority))
		}
		fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", r.Platform, r.Track, r.Version, r.Build, r.Status,
			or(strings.Join(detail, ", "), "-"), r.Source, r.UpdateTime.Local().Format("2006-01-02 15:04"))
	}
	if n == 0 {
		fmt.Fprintln(env.Stdout, "  nothing yet; `patchpilot store upload` records the first build")
		return
	}
	_ = tw.Flush()
}

// printLive prints one platform's state as the store reports it.
func printLive(ctx context.Context, env Env, f storeFlags) error {
	if f.platform == "android" {
		p, err := openPlay(ctx, env, f.key)
		if errors.Is(err, errNoStoreKey) {
			fmt.Fprintln(env.Stdout, "Live from Google Play: no key on this machine (--key or PATCHPILOT_PLAY_KEY_FILE)")
			return nil
		}
		if err != nil {
			return err
		}
		s, err := openStoreSession(ctx, env, f)
		if err != nil {
			return err
		}
		tracks, err := p.Tracks(ctx, s.storeID)
		if err != nil {
			return fmt.Errorf("google play: %w", err)
		}
		fmt.Fprintf(env.Stdout, "Live from Google Play (%s):\n", s.storeID)
		for _, t := range tracks {
			for _, r := range t.Releases {
				fmt.Fprintf(env.Stdout, "  %-12s version code %s  %s %s\n", t.Name, buildOf(r.VersionCodes), r.Status, livePercent(r))
			}
		}
		return nil
	}
	a, err := openAppStore(env, f.key)
	if errors.Is(err, errNoStoreKey) {
		fmt.Fprintln(env.Stdout, "Live from App Store Connect: no key on this machine (--key, --key-id, --issuer-id or PATCHPILOT_ASC_*)")
		return nil
	}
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
	versions, err := a.Versions(ctx, appID)
	if err != nil {
		return fmt.Errorf("app store connect: %w", err)
	}
	fmt.Fprintf(env.Stdout, "Live from App Store Connect (%s):\n", s.storeID)
	for _, v := range versions {
		phased := ""
		if ph, err := a.PhasedRelease(ctx, v.ID); err == nil && ph != nil {
			phased = fmt.Sprintf("  phased %s day %d", ph.State, ph.CurrentDayNumber)
		}
		fmt.Fprintf(env.Stdout, "  %-12s %s%s\n", v.VersionString, v.State, phased)
	}
	return nil
}

func livePercent(r play.Release) string {
	if r.Status == play.StatusInProgress || r.Status == play.StatusHalted {
		return percent(r)
	}
	return ""
}
