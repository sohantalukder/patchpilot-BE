package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/sohantalukder/patchpilot/internal/cli/apiclient"
)

// maxCommits is the most commits one build's upload takes.
const maxCommits = 500

// gitLogFormat puts each commit on a record separator, its fields on unit separators, then its changed paths.
const gitLogFormat = "--format=%x1e%H%x1f%an%x1f%aI%x1f%s"

// monitorCommits uploads the commits one build was made from, read from the project's git (ADR-0052 §2). Author
// emails are never read.
func monitorCommits(ctx context.Context, args []string, env Env) error {
	fs := flags("monitor commits", env)
	platform := fs.String("platform", "", "android or ios")
	appVersion := fs.String("app-version", "", "the store version, as the SDK reports it")
	appBuild := fs.String("app-build", "", "the build (versionCode or CFBundleVersion), as the SDK reports it")
	since := fs.String("since", "", "the commit or tag of the previous release; default the latest tag before HEAD")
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
	from := *since
	if from == "" {
		if out, err := git(ctx, *dir, "describe", "--tags", "--abbrev=0", "HEAD^"); err == nil {
			from = strings.TrimSpace(out)
		}
	}
	rangeArgs := []string{"log", "--no-merges", gitLogFormat, "--name-only", fmt.Sprintf("--max-count=%d", maxCommits)}
	if from != "" {
		rangeArgs = append(rangeArgs, from+"..HEAD")
	} else {
		rangeArgs = append(rangeArgs, "HEAD")
	}
	out, err := git(ctx, *dir, rangeArgs...)
	if err != nil {
		return err
	}
	commits, err := parseGitLog(out)
	if err != nil {
		return err
	}
	if len(commits) == 0 {
		return fmt.Errorf("no commits between %s and HEAD", from)
	}
	project, c, err := projectClient(env, *dir)
	if err != nil {
		return err
	}
	res, err := c.PutReleaseCommitsWithResponse(ctx, project.AppID, apiclient.PutReleaseCommitsRequest{Platform: apiclient.Platform(*platform),
		AppVersion: *appVersion, AppBuild: *appBuild, Commits: commits})
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if res.JSON200 == nil {
		return apiError(res.StatusCode(), res.Body)
	}
	fmt.Fprintf(env.Stdout, "Uploaded %d commits for %s %s (%s).\n", res.JSON200.Commits, *appVersion, *appBuild, *platform)
	return nil
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return "", fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(stderr.String()))
		}
		return "", fmt.Errorf("could not run git: %w", err)
	}
	return string(out), nil
}

// parseGitLog reads gitLogFormat output with --name-only.
func parseGitLog(out string) ([]apiclient.ReleaseCommit, error) {
	var commits []apiclient.ReleaseCommit
	for _, rec := range strings.Split(out, "\x1e") {
		if strings.TrimSpace(rec) == "" {
			continue
		}
		head, files, _ := strings.Cut(rec, "\n")
		f := strings.Split(head, "\x1f")
		if len(f) != 4 {
			return nil, fmt.Errorf("unexpected git log line %q", head)
		}
		t, err := time.Parse(time.RFC3339, f[2])
		if err != nil {
			return nil, fmt.Errorf("commit %s: %w", f[0], err)
		}
		c := apiclient.ReleaseCommit{Sha: f[0], Author: f[1], Time: t, Subject: f[3], Files: []string{}}
		for _, p := range strings.Split(files, "\n") {
			if p = strings.TrimSpace(p); p != "" && len(c.Files) < 100 {
				c.Files = append(c.Files, p)
			}
		}
		commits = append(commits, c)
	}
	return commits, nil
}
