package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

// login checks an API token against the API and saves it with the API URL.
func login(ctx context.Context, args []string, env Env) error {
	fs := flags("login", env)
	apiURL := fs.String("api-url", "", "the customer API origin, e.g. https://api.patchpilot.example")
	fromStdin := fs.Bool("token-stdin", false, "read the token from standard input instead of prompting")
	if err := parse(fs, args); err != nil {
		return err
	}
	if *apiURL == "" {
		*apiURL = env.Getenv(envAPIURL)
	}
	if err := required(fs, map[string]string{"api-url": *apiURL}); err != nil {
		return err
	}
	if err := checkAPIURL(*apiURL); err != nil {
		return err
	}
	if !*fromStdin {
		fmt.Fprint(env.Stderr, "Paste an API token (create one under the organization's API tokens; input is visible): ")
	}
	line, err := bufio.NewReader(env.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return errors.New("no token was given")
	}
	token := strings.TrimSpace(line)
	if !strings.HasPrefix(token, "ppat_") {
		return errors.New("that is not a PatchPilot API token (they start with ppat_)")
	}

	c, err := client(env, *apiURL, token)
	if err != nil {
		return err
	}
	res, err := c.GetTokenWithResponse(ctx)
	if err != nil {
		return fmt.Errorf("could not reach %s: %w", *apiURL, err)
	}
	if res.JSON200 == nil {
		return apiError(res.StatusCode(), res.Body)
	}
	if err := saveConfig(env, userConfig{APIURL: normalizeAPIURL(*apiURL), Token: token}); err != nil {
		return fmt.Errorf("could not save credentials: %w", err)
	}
	scopes := make([]string, len(res.JSON200.Data.Scopes))
	for i, s := range res.JSON200.Data.Scopes {
		scopes[i] = string(s)
	}
	fmt.Fprintf(env.Stdout, "Logged in to %s with token %s\nOrganization: %s\nScopes: %s\nSaved to %s (readable only by you).\n",
		normalizeAPIURL(*apiURL), mask(token), res.JSON200.Data.OrganizationId, strings.Join(scopes, ", "), configPath(env))
	return nil
}

// logout deletes the saved credentials.
func logout(_ context.Context, args []string, env Env) error {
	if err := parse(flags("logout", env), args); err != nil {
		return err
	}
	if err := os.Remove(configPath(env)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	fmt.Fprintln(env.Stdout, "Logged out. Revoke the token in the dashboard if it may have leaked.")
	return nil
}
