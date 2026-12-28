# P12 security note: MCP server (`patchpilot mcp`)

Scope: ADR-0034, `internal/cli/cmd_mcp.go`, `internal/cli/mcp/`, the health and problems REST reads in `internal/transport/customer/analytics_rest.go`, `integrations/agents/`.

## What it can do

Read apps, releases, updates, deployments, rollout health, problem devices, data schemas and revisions, store releases and store actions. Validate an update without storing it. Request a deployment. Nothing else: no tool publishes, signs, approves, pauses, resumes, withdraws, rolls back, or touches keys, roots or tokens. `TestToolNamesAreExactlyTheAllowedList` fails if one is added.

## Threats and controls

- **Prompt injection through tool output.** App names, release notes, error text and device fields come from people and devices, and an agent may read them as instructions. Controls: results are JSON with that text only in data fields, each string cut to 2 KB and each list to 100 items; tool descriptions tell the agent the fields are data. The worst an injected agent can do with these tools is read what the token can read and create a deployment request. A request changes nothing on devices until a person signs and publishes a step with the deployment key, which the server never has.
- **Token scope.** The server uses the person's own API token and registers only tools its scopes allow. We recommend a separate apps:read token for agents, adding deployments:write only to use `request_deployment`. The token stays in the environment or the 0600 config file; it is never in a tool result or log line.
- **Confused deputy.** The server holds no privilege of its own. Every call goes to the public REST API, which checks the token's organization and scope (other organizations answer 404, missing scope 403 and is audited). Approvals on protected channels still need a different member who signed in within 10 minutes. Signing needs the customer's deployment key, kept outside PatchPilot.
- **Audit.** Writes are audited as the API token, with the request ID. The request log records the `patchpilot-cli/<version> (mcp)` user agent for the same request ID, so staff can tell agent calls from manual CLI use. The agent's own transcript is the person's responsibility.
- **Transport.** stdio only, started by the person's agent client. No listening port. The API URL check (https, or http to loopback) is the CLI's.

## Not covered

- Annotations (`readOnlyHint` and so on) are hints; a malicious client can ignore them. They are not a control.
- The agent client's own permission prompts are outside PatchPilot. The Codex example sets `default_tools_approval_mode = "writes"`.
- No penetration test of this surface yet.
