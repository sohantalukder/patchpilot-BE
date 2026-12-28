# ADR-0034: MCP server in the CLI, read and draft only

Status: Accepted (founder decision, 2026-12-28: MCP = read + drafts)

## Context

People want to ask Claude Code, Codex or another AI agent how a rollout is going, and have it prepare the next step. The plan (§17) allows MCP tools that read status and create drafts, with the same RBAC and approvals for deploys and no privileged shortcuts. AI suggestions never publish a patch on their own.

## Decision

1. **`patchpilot mcp`** runs a Model Context Protocol server over stdio inside the CLI, using the official Go SDK (`github.com/modelcontextprotocol/go-sdk` v1.9.1, protocol 2026-07-28). No HTTP transport: the server runs on the person's machine with the person's token, like every other CLI command.
2. **Same API, same token.** Every tool calls the public customer REST API (`api/customer.v1.yaml`) through the CLI's generated client, with the CLI's credentials (`PATCHPILOT_TOKEN`/`PATCHPILOT_API_URL` or the saved login). The server enforces nothing itself; the API's token scopes, tenant checks, approvals and audit apply unchanged. Requests carry `User-Agent: patchpilot-cli/<version> (mcp)`.
3. **Tools by scope.** On start the server reads `GET /v1/token` and registers only the tools the token's scopes allow. Fourteen read tools (apps:read, data:read, store:read) and two drafts:
   - `validate_update` (updates:write): runs the draft checks and stores nothing.
   - `request_deployment` (deployments:write): creates a deployment request. It reaches no device. A person still prepares and signs each step with the deployment key and publishes it with the CLI; protected channels also need another member's approval in the console.
4. **No tool may** publish, approve, pause, resume, withdraw, roll back, sign, touch keys or trust roots, or manage tokens. A unit test fails if any tool name outside the fixed list appears.
5. **Two REST reads** are added so a token can see rollout health: `GET /v1/apps/{appId}/updates/{updateId}/health` and `.../problems` (apps:read). They call the same domain methods as the console's Analytics RPCs, with the same tenant checks.
6. **Output** is structured JSON. Free text from the API (names, notes, error details) goes only in data fields, each cut to 2 KB, and lists to 100 items. Tool descriptions say so.
7. **Agent skills and a Claude Code plugin** live in `integrations/agents/`. They guide a person through the CLI and always hand signing, publishing, approvals and key commands back to the person.

## Consequences

- An agent with a deployments:write token can create deployment requests a person did not intend. They stay inert until a person signs a step, and the console shows them. We recommend apps:read only unless the person wants `request_deployment`.
- The MCP server adds no new server-side permission or endpoint beyond the two health reads.
- Tool annotations are hints for the client, not a control. The control is the token's scope and the signing key, which the agent never holds.
- No remote (HTTP) MCP server. If one is ever wanted, it needs its own ADR (OAuth, per-user consent, rate limits).
