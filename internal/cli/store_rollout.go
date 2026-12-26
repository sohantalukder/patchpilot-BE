package cli

import (
	"context"
	"fmt"
)

// storeRollout changes a staged Play rollout or an Apple phased release.
func storeRollout(ctx context.Context, args []string, env Env) error {
	fs := flags("store rollout", env)
	var f storeFlags
	f.register(fs, env, true)
	track := fs.String("track", "production", "android: the Play track")
	version := fs.String("version", "", "ios: the App Store version, e.g. 1.2.0")
	pct := fs.Float64("percent", 0, "android: the new share of users in percent (100 completes)")
	pause := fs.Bool("pause", false, "halt the rollout (Play) or pause the phased release (iOS)")
	resume := fs.Bool("resume", false, "resume it")
	complete := fs.Bool("complete", false, "release to everyone")
	if err := parse(fs, args); err != nil {
		return err
	}
	if err := f.checkPlatform(fs); err != nil {
		return err
	}
	var ops []string
	if *pct != 0 {
		ops = append(ops, "rollout")
	}
	for op, on := range map[string]bool{"halt": *pause, "resume": *resume, "complete": *complete} {
		if on {
			ops = append(ops, op)
		}
	}
	if len(ops) != 1 {
		fmt.Fprintln(fs.Output(), "give exactly one of --percent, --pause, --resume or --complete")
		return errUsage
	}
	op := ops[0]
	if f.platform == "ios" {
		if op == "rollout" {
			fmt.Fprintln(fs.Output(), "Apple's phased release has no share to set; use --pause, --resume or --complete")
			return errUsage
		}
		if err := required(fs, map[string]string{"version": *version}); err != nil {
			return err
		}
		return rolloutIOS(ctx, env, f, *version, op)
	}
	if *pct < 0 || *pct > 100 {
		fmt.Fprintln(fs.Output(), "--percent must be above 0 and at most 100")
		return errUsage
	}
	if *pct == 100 {
		op = "complete"
	}
	return rolloutAndroid(ctx, env, f, *track, op, *pct)
}
