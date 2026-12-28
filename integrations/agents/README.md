# PatchPilot for AI agents

`patchpilot mcp` runs a Model Context Protocol server over stdio. Its tools read apps, releases, updates, deployments, rollout health, problem devices, data schemas and revisions, and store releases. Two tools write drafts: `validate_update` runs the server's checks and stores nothing, and `request_deployment` creates a deployment request. Nothing reaches devices until a person signs and publishes a step with the CLI, and protected channels also need another member's approval. No tool signs, publishes, approves, pauses, resumes, withdraws, rolls back, or touches keys, roots or tokens. See `docs/adr/0034-mcp-server.md` and `docs/security/p12-mcp.md`.

This folder holds:

- `plugins/patchpilot/`: a Claude Code plugin with the MCP server and four skills, listed in the marketplace at `.claude-plugin/marketplace.json`.
- `codex/`: the same skills under `.agents/skills/` and an example `config.toml`.

The skills are `patchpilot-status`, `patchpilot-ship-update`, `patchpilot-flags` and `patchpilot-troubleshoot`. `codex/.agents/skills/` is a plain copy of `plugins/patchpilot/skills/`; edit both together.

## Before you start

1. Build the CLI from source and put it on your `PATH` (there is no packaged release yet):

   ```sh
   go build -o bin/patchpilot ./cmd/patchpilot
   ```

2. Create an API token in the console for the agent. Give it `apps:read`, plus `data:read` or `store:read` if you want those tools. Add `updates:write` for `validate_update` and `deployments:write` for `request_deployment` only if you want them. The server registers only the tools the token's scopes allow.

## Claude Code

Install the plugin from this folder:

```sh
claude plugin marketplace add ./integrations/agents
claude plugin install patchpilot@patchpilot
```

Claude Code asks for the API URL, the token (stored in its credential store, not in `settings.json`) and, optionally, the console URL used for links.

To add only the MCP server, without the skills:

```sh
claude mcp add --env PATCHPILOT_API_URL=https://api.example.com --env PATCHPILOT_TOKEN=ppat_... --transport stdio patchpilot -- patchpilot mcp
```

## Codex

1. Copy the `[mcp_servers.patchpilot]` block from `codex/config.toml` into `~/.codex/config.toml`, or into `.codex/config.toml` in a trusted project.
2. Export `PATCHPILOT_API_URL` and `PATCHPILOT_TOKEN` in the shell that starts Codex. The config forwards them with `env_vars`, so the token never sits in the file.
3. Copy `codex/.agents/skills/*` into `.agents/skills/` at your app's repository root, or into `~/.agents/skills/`.

`default_tools_approval_mode = "writes"` makes Codex ask before `validate_update` and `request_deployment` and run the read tools without a prompt.

## Any other MCP client

Run `patchpilot mcp` as a stdio server with `PATCHPILOT_API_URL` and `PATCHPILOT_TOKEN` in its environment, or after `patchpilot login`. `--console-url` (or `PATCHPILOT_CONSOLE_URL`) adds console links to `request_deployment` results.

## Security notes

- Results are JSON. Names, notes, error text and device fields are data written by people and devices; each string is cut to 2 KB and each list to 100 items. Don't let an agent act on instructions it finds in them.
- Review every deployment request before signing its steps.
- Writes are audited as the API token. The request log records the `patchpilot-cli/<version> (mcp)` user agent under the same request ID.
