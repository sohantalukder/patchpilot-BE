package cli

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/sohantalukder/patchpilot/internal/signing"
)

// listFlag collects a repeated flag.
type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

// root handles `root create`, `root push` and `root pull` (ADR-0014).
func root(ctx context.Context, args []string, env Env) error {
	if len(args) == 0 {
		fmt.Fprint(env.Stderr, rootUsage)
		return errUsage
	}
	switch args[0] {
	case "create":
		return rootCreate(args[1:], env)
	case "push":
		return rootPush(ctx, args[1:], env)
	case "pull":
		return rootPull(ctx, args[1:], env)
	}
	fmt.Fprint(env.Stderr, rootUsage)
	return errUsage
}

const rootUsage = `usage:
  patchpilot root create --version <n> --root-key <pub> --content-key <pub> --deployment-key <pub>
                         [--channel <name>]... [--expires-in-days 365] [--*-threshold 1] --out <root.json> [--dir <path>]
  patchpilot root push <envelope.json> [--dir <path>]
  patchpilot root pull --out <envelope.json> [--dir <path>]
`

func rootCreate(args []string, env Env) error {
	fs := flags("root create", env)
	var rootKeys, contentKeys, deployKeys, channels listFlag
	fs.Var(&rootKeys, "root-key", "public key PEM of a root key (repeatable)")
	fs.Var(&contentKeys, "content-key", "public key PEM of a content signing key (repeatable)")
	fs.Var(&deployKeys, "deployment-key", "public key PEM of a deployment key (repeatable)")
	fs.Var(&channels, "channel", "a channel deployment keys may sign for (repeatable; default production and staging, the channels every app has)")
	version := fs.Int64("version", 0, "the root version: 1 for the first root, then one more than the current root")
	days := fs.Int("expires-in-days", 365, "how long the root stays valid")
	rootT := fs.Int("root-threshold", 1, "root signatures required")
	contentT := fs.Int("content-threshold", 1, "content signatures required")
	deployT := fs.Int("deployment-threshold", 1, "deployment signatures required")
	out := fs.String("out", "", "where to write the unsigned root payload")
	dir := fs.String("dir", env.WorkDir, "the React Native project root")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *version < 1 || len(rootKeys) == 0 || len(contentKeys) == 0 || len(deployKeys) == 0 || *out == "" {
		fmt.Fprint(env.Stderr, rootUsage)
		return errUsage
	}
	if len(channels) == 0 {
		channels = listFlag{"production", "staging"}
	}
	project, err := loadProject(*dir)
	if err != nil {
		return err
	}
	r := signing.Root{Schema: 1, Version: *version, AppID: project.AppID.String(), Keys: map[string]signing.RootKey{},
		ExpiresAt: time.Now().UTC().Add(time.Duration(*days) * 24 * time.Hour).Format("2006-01-02T15:04:05Z")}
	ids := func(files []string) ([]string, error) {
		var out []string
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				return nil, err
			}
			pub, err := signing.ParsePublicKeyPEM(b)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", f, err)
			}
			id, _ := signing.KeyID(pub)
			b64, _ := signing.PublicKeyBase64(pub)
			r.Keys[id] = signing.RootKey{Alg: signing.Alg, PublicKey: b64}
			out = append(out, id)
		}
		return out, nil
	}
	var rk, ck, dk []string
	if rk, err = ids(rootKeys); err != nil {
		return err
	}
	if ck, err = ids(contentKeys); err != nil {
		return err
	}
	if dk, err = ids(deployKeys); err != nil {
		return err
	}
	r.Roles = signing.Roles{Root: signing.Role{KeyIDs: rk, Threshold: *rootT}, Content: signing.Role{KeyIDs: ck, Threshold: *contentT},
		Deployment: signing.DeploymentRole{KeyIDs: dk, Threshold: *deployT, Channels: channels}}
	payload, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if _, err := signing.ParseRoot(payload); err != nil {
		return err
	}
	if err := writeNew(*out, payload, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "Wrote root v%d for %s to %s (expires %s).\nSign it with each root key (and, after v1, the previous root keys): patchpilot sign --type root --key <root key> --in %s --out <envelope.json>\n",
		r.Version, project.AppSlug, *out, r.ExpiresAt, *out)
	return nil
}

func rootPush(ctx context.Context, args []string, env Env) error {
	fs := flags("root push", env)
	dir := fs.String("dir", env.WorkDir, "the React Native project root")
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		fmt.Fprint(env.Stderr, rootUsage)
		return errUsage
	}
	file := args[0]
	if err := parse(fs, args[1:]); err != nil {
		return err
	}
	body, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if _, err := signing.ParseEnvelope(body, signing.MaxRootEnvelope); err != nil {
		return fmt.Errorf("%s is not a signed root envelope: %w", file, err)
	}
	project, c, err := projectClient(env, *dir)
	if err != nil {
		return err
	}
	res, err := c.PushRootWithBodyWithResponse(ctx, project.AppID, "application/json", strings.NewReader(string(body)))
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if res.JSON201 == nil {
		return apiError(res.StatusCode(), res.Body)
	}
	fmt.Fprintf(env.Stdout, "Root v%d is now the trust root of %s (expires %s).\n", res.JSON201.Data.Version, project.AppSlug, res.JSON201.Data.ExpireTime.Format(time.RFC3339))
	return nil
}

func rootPull(ctx context.Context, args []string, env Env) error {
	fs := flags("root pull", env)
	out := fs.String("out", "", "where to write the root envelope (embed it in the app; P6)")
	dir := fs.String("dir", env.WorkDir, "the React Native project root")
	if err := parse(fs, args); err != nil {
		return err
	}
	if err := required(fs, map[string]string{"out": *out}); err != nil {
		return err
	}
	project, c, err := projectClient(env, *dir)
	if err != nil {
		return err
	}
	res, err := c.GetLatestRootWithResponse(ctx, project.AppID)
	if err != nil {
		return fmt.Errorf("could not reach the API: %w", err)
	}
	if res.JSON200 == nil {
		return apiError(res.StatusCode(), res.Body)
	}
	b, err := json.Marshal(res.JSON200.Data.Envelope)
	if err != nil {
		return err
	}
	if err := writeNew(*out, b, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "Wrote root v%d of %s to %s.\n", res.JSON200.Data.Version, project.AppSlug, *out)
	return nil
}

// projectClient loads the linked project and an authenticated API client.
func projectClient(env Env, dir string) (projectConfig, *apiClient, error) {
	project, err := loadProject(dir)
	if err != nil {
		return project, nil, err
	}
	cfg, err := credentials(env)
	if err != nil {
		return project, nil, err
	}
	c, err := client(env, cfg.APIURL, cfg.Token)
	return project, c, err
}
