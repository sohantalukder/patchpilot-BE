package cli

import (
	"context"
	"fmt"
	"io"
	"net/http"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/sohantalukder/patchpilot/internal/cli/apiclient"
	"github.com/sohantalukder/patchpilot/internal/cli/mcp"
)

// mcpCommand runs the MCP server on stdin and stdout (ADR-0034). Its tools
// read and draft only; signing and publishing stay with the person.
func mcpCommand(ctx context.Context, args []string, env Env) error {
	fs := flags("mcp", env)
	console := fs.String("console-url", env.Getenv("PATCHPILOT_CONSOLE_URL"), "the console origin, for links in results")
	if err := parse(fs, args); err != nil {
		return err
	}
	srv, err := mcpServer(ctx, env, *console)
	if err != nil {
		return err
	}
	return srv.Run(ctx, &sdk.IOTransport{Reader: io.NopCloser(env.Stdin), Writer: nopWriteCloser{env.Stdout}})
}

// mcpServer checks the credentials and builds a server with the tools the token's scopes allow.
func mcpServer(ctx context.Context, env Env, console string) (*sdk.Server, error) {
	cfg, err := credentials(env)
	if err != nil {
		return nil, err
	}
	c, err := apiclient.NewClientWithResponses(normalizeAPIURL(cfg.APIURL),
		apiclient.WithHTTPClient(env.HTTP),
		apiclient.WithRequestEditorFn(func(_ context.Context, r *http.Request) error {
			r.Header.Set("Authorization", "Bearer "+cfg.Token)
			r.Header.Set("User-Agent", "patchpilot-cli/"+Version+" (mcp)")
			return nil
		}))
	if err != nil {
		return nil, err
	}
	tok, err := c.GetTokenWithResponse(ctx)
	if err != nil {
		return nil, fmt.Errorf("could not reach the API: %w", err)
	}
	if tok.JSON200 == nil {
		return nil, apiError(tok.StatusCode(), tok.Body)
	}
	return mcp.NewServer(mcp.Options{Client: c, Token: tok.JSON200.Data, Console: console, Version: Version}), nil
}

type nopWriteCloser struct{ io.Writer }

func (nopWriteCloser) Close() error { return nil }
