package cli

import (
	"context"
	"fmt"
	"text/tabwriter"
)

// status shows the linked app, its channels and its most recent releases.
func status(ctx context.Context, args []string, env Env) error {
	fs := flags("status", env)
	dir := fs.String("dir", env.WorkDir, "the React Native project root")
	if err := parse(fs, args); err != nil {
		return err
	}
	project, err := loadProject(*dir)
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
	app, err := c.GetAppWithResponse(ctx, project.AppID)
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if app.JSON200 == nil {
		return apiError(app.StatusCode(), app.Body)
	}
	releases, err := c.ListReleasesWithResponse(ctx, project.AppID)
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if releases.JSON200 == nil {
		return apiError(releases.StatusCode(), releases.Body)
	}

	a := app.JSON200
	fmt.Fprintf(env.Stdout, "%s (%s)\n", a.Data.Name, a.Data.Slug)
	if a.Data.Platforms.Android != nil {
		fmt.Fprintf(env.Stdout, "  android  %s\n", *a.Data.Platforms.Android)
	}
	if a.Data.Platforms.Ios != nil {
		fmt.Fprintf(env.Stdout, "  ios      %s\n", *a.Data.Platforms.Ios)
	}
	if a.Data.Channels != nil {
		fmt.Fprint(env.Stdout, "Channels:")
		for _, ch := range *a.Data.Channels {
			if ch.Protected {
				fmt.Fprintf(env.Stdout, " %s (protected)", ch.Name)
			} else {
				fmt.Fprintf(env.Stdout, " %s", ch.Name)
			}
		}
		fmt.Fprintln(env.Stdout)
	}
	list := releases.JSON200.Data.Releases
	if len(list) == 0 {
		fmt.Fprintln(env.Stdout, "No releases yet. Register one with `patchpilot release register`.")
		return nil
	}
	fmt.Fprintln(env.Stdout, "Recent releases:")
	tw := tabwriter.NewWriter(env.Stdout, 2, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "  PLATFORM\tVERSION\tBUILD\tRUNTIME\tREGISTERED")
	for i, r := range list {
		if i == 10 {
			break
		}
		fmt.Fprintf(tw, "  %s\t%s\t%s\t%s…\t%s\n", r.Platform, r.Version, r.Build, r.Fingerprint[:16], r.CreateTime.Local().Format("2006-01-02 15:04"))
	}
	return tw.Flush()
}
