package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/sohantalukder/patchpilot/internal/cli/apiclient"
)

// client is the typed REST client authenticated with token.
func client(env Env, apiURL, token string) (*apiclient.ClientWithResponses, error) {
	return apiclient.NewClientWithResponses(normalizeAPIURL(apiURL),
		apiclient.WithHTTPClient(env.HTTP),
		apiclient.WithRequestEditorFn(func(_ context.Context, r *http.Request) error {
			r.Header.Set("Authorization", "Bearer "+token)
			r.Header.Set("User-Agent", "patchpilot-cli")
			return nil
		}))
}

// apiError turns a non-success response into a message for the user: the
// server's problem detail when present (it never contains internal text),
// otherwise a plain explanation of the status.
func apiError(status int, body []byte) error {
	var p struct {
		Detail string `json:"detail"`
		Code   string `json:"code"`
	}
	_ = json.Unmarshal(body, &p)
	switch {
	case status == http.StatusUnauthorized:
		return fmt.Errorf("the API token was refused (missing, expired or revoked); run `patchpilot login` again")
	case status == http.StatusForbidden:
		return fmt.Errorf("the API token lacks the scope for this (apps:read to read; releases:write, artifacts:write, roots:write, updates:write, deployments:write, data:write or store:write to change things; data:read and store:read for data and store releases)")
	case status == http.StatusNotFound:
		return fmt.Errorf("not found: the app doesn't exist or belongs to another organization")
	case status == http.StatusTooManyRequests:
		return fmt.Errorf("rate limited by the API; wait a minute and retry")
	case p.Detail != "":
		return fmt.Errorf("the API refused the request (%d %s): %s", status, p.Code, p.Detail)
	default:
		return fmt.Errorf("the API answered %d", status)
	}
}

// apiClient is the generated REST client.
type apiClient = apiclient.ClientWithResponses
