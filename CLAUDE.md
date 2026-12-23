# Claude Code — Repository instructions for PatchPilot

Read IMPLEMENTATION_PLAN.md before changing anything. PatchPilot is a working name; it is not a cleared trademark. The plan defines scope, architecture, security gates and ordered milestone acceptance criteria. Do not implement the entire platform in one session.

## Non-negotiable decisions

- Go backend: net/http + chi, pgx/sqlc, PostgreSQL, Goose, Redis and River. No Node.js backend. TypeScript is permitted in independent Next.js frontends.
- Separate customer dashboard, staff administration dashboard, marketing/docs, Go customer API, private staff API, public update-delivery API and Go worker. Share reviewed domain packages, not credentials or privilege boundaries.
- Hybrid API (ADR-0010, founder decision 2026-12-23): Connect RPC with `.proto` contracts for the first-party dashboards; REST/OpenAPI contracts for the CLI/CI, mobile delivery and webhooks. No direct database access from frontend. No Expo dependency or protocol.
- Bare React Native first; Flutter compiled-code OTA is gated R&D; KMP and native SDKs initially support approved assets, data, flags, config and store release management. Never promise arbitrary native executable replacement or app review bypass.
- Customer-controlled signing, immutable verified artifacts, distinct deployment authorization, safe fallback, least privilege, explicit tenant authorization, private network, auditable high-risk actions.
- No production secret in source/client code, no disabled certificate validation, homemade cryptography, generic staff impersonation or arbitrary SQL/shell admin functionality.
- Never describe the system as unhackable, compliant, audited or production-ready without evidence. A passing unit test is not a penetration test.
- Do not provision paid or production cloud services, credentials, payment accounts, signing keys or live deployments without explicit human approval.

## Workflow for every session

1. Inspect repository, instructions, working tree, existing dependencies and user changes. Do not discard user work.
2. Read the plan and docs/PROGRESS.md if present. Identify the earliest approved incomplete milestone. Propose one small vertical slice and affected files. First session: P0 only.
3. Write/update architecture decision record and matching security/test note before consequential changes. Do not silently alter scope or guarantees.
4. Implement real persistence and authorization, not a UI-only simulation. Test doubles only in tests or isolated demo mode. No fabricated metrics or placeholder successful responses.
5. Create/update REST contracts, migrations and parameterized queries; regenerate clients. Test positive, negative, unauthorized, cross-tenant, replay, limits and recovery paths where applicable.
6. Run the applicable formatting, lint, static analysis, integration, race and security checks. Record commands and actual results. Missing tool/environment is a blocker, not a passing check.
7. Update docs/PROGRESS.md with completed/pending acceptance criteria, unresolved risks, commands/results, changed files and next slice. Mark complete only if gates actually pass.
8. Stop at milestone boundaries and request review before proceeding. Do not bypass controls, deploy, force-push, commit secrets or destructively alter customer data. Prefer narrow commits and reversible migrations.

## Initial Claude Code prompt

Read CLAUDE.md and IMPLEMENTATION_PLAN.md completely. Inspect the repository. Begin P0 only: write architecture ADRs, threat model, framework compatibility and an ordered milestone tracker. Identify blockers and decisions that need me. Do not provision services, write production code or start P1. Show files created, verification results and P1 proposal.

## Subsequent milestone prompt

Read CLAUDE.md, IMPLEMENTATION_PLAN.md and docs/PROGRESS.md. Continue the earliest approved incomplete milestone only. Implement one testable vertical slice with real REST contract, authorization, persistence, tests and documentation. Run applicable acceptance checks and report evidence, limitations, and blockers. Stop at the phase gate and show the next step. Do not bypass security controls or silently change architecture.

Use current official documentation; verify dependency and API versions. Record major decisions in docs/adr/ and security analysis in docs/security/.
