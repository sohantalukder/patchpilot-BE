package cli

import (
	"context"
	"fmt"
	"slices"

	"github.com/sohantalukder/patchpilot/internal/fingerprint"
)

// initProject links the project directory to an app by its slug, writing patchpilot.json.
func initProject(ctx context.Context, args []string, env Env) error {
	fs := flags("init", env)
	slug := fs.String("app", "", "the app's slug, as shown in the dashboard")
	dir := fs.String("dir", env.WorkDir, "the React Native project root")
	if err := parse(fs, args); err != nil {
		return err
	}
	if err := required(fs, map[string]string{"app": *slug}); err != nil {
		return err
	}
	if err := fingerprint.CheckProject(*dir); err != nil {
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
	res, err := c.ListAppsWithResponse(ctx)
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if res.JSON200 == nil {
		return apiError(res.StatusCode(), res.Body)
	}
	var slugs []string
	for _, app := range res.JSON200.Data.Apps {
		if app.Slug == *slug {
			if err := saveProject(*dir, projectConfig{AppID: app.Id, AppSlug: app.Slug}); err != nil {
				return err
			}
			fmt.Fprintf(env.Stdout, "Linked %s to %q (%s). Commit %s; it holds no secrets.\n", *dir, app.Name, app.Slug, projectFile)
			return nil
		}
		slugs = append(slugs, app.Slug)
	}
	slices.Sort(slugs)
	return fmt.Errorf("no app with slug %q in this organization (apps: %v); register it in the dashboard first", *slug, slugs)
}
