# ADR-0010: Hybrid REST and Connect RPC

Status: Accepted 2026-12-23 (founder decision). Amends ADR-0002 items 4 and 5 and ADR-0009 items 3 and 4. The plan's "REST/OpenAPI only" applies to the REST surfaces below.
Date: 2026-12-23

## Context

The founder rejected copying OpenAPI contracts into the frontend repository and asked for a hybrid: RPC for the first-party dashboards, REST where outside clients need a stable HTTP API.

## Decision

1. Who uses what:

   | Caller | Protocol | Contract | Surface |
   |---|---|---|---|
   | Customer dashboard (browser) | Connect RPC | `proto/patchpilot/{common,customer}/v1` | customer-api |
   | Staff admin dashboard (browser) | Connect RPC | `proto/patchpilot/{common,admin}/v1` | admin-api |
   | CLI and customer CI | REST | `api/customer.v1.yaml` | customer-api |
   | Mobile SDKs | REST | `api/delivery.v1.yaml` | delivery-api |
   | Payment and other webhooks | REST | per provider | webhook ingress |
   | Ops health checks | REST | `/healthz`, `/readyz` | every binary |

   The delivery API never serves RPC. Devices stay on plain REST so SDKs in every framework can call it without generated code.
2. Connect RPC (connectrpc.com, Apache-2.0) runs over ordinary HTTP. The dashboards use the Connect protocol with JSON bodies via POST, behind the same same-origin `/api` proxy, host-only session cookies, CSRF token and Origin checks as REST (ADR-0003). No gRPC-Web proxy or HTTP/2-only setup is needed.
3. Contracts are `.proto` files under `proto/`, linted by `buf lint` (STANDARD rules). From P2 on, `buf breaking` checks each change against `main`. Go code is generated with local `protoc-gen-go` and `protoc-gen-connect-go` plugins. TypeScript is generated with `protoc-gen-es`. No remote Buf Schema Registry plugins or accounts are used.
4. RPC and REST are thin transports over the same domain services. Authorization, tenant scoping, validation of business rules and audit happen in the domain service, never in the transport. An operation exists on a transport only if a client of that transport needs it.
5. The TypeScript client types ship as a versioned private npm package, `@sohantalukder/patchpilot-rpc`, built from `sdk/ts/` in this repository and published to GitHub Packages by CI when a `sdk-v*` tag is pushed. patchpilot-FE pins an exact version. Installing needs a read-only GitHub token (`read:packages`) in the developer's `.npmrc` and the FE CI secrets. No contract files are copied between repositories.
6. REST surfaces serve their OpenAPI document at `/openapi.yaml` and Swagger UI at `/docs`. Swagger UI assets come from a pinned CDN version with Subresource Integrity under a page-specific CSP.
7. Errors: REST uses RFC 9457 problem details; RPC uses Connect error codes with safe messages. Neither ever carries internal error text, SQL, stack traces or another tenant's existence.
8. Limits: RPC handlers enforce the same body limit as REST (1 MiB default) and accept only the Connect protocol over POST. Compression and GET for side-effect-free methods stay off until needed.

## Consequences

- Two contract formats to maintain (proto for RPC, OpenAPI for REST). Mitigation: both are thin over shared domain services, and each has its own lint and conformance tests.
- A dashboard-facing change needs a backend release, an SDK tag, then a version bump in patchpilot-FE. Breaking proto changes are caught by `buf breaking` and by FE typecheck against the pinned SDK.
- GitHub Packages needs a token even for installs. A lost or leaked token gives read access to the SDK only, which reveals the RPC contract, not secrets.
- Swagger UI depends on a CDN at view time; the API itself does not.

## Alternatives considered

- Copying OpenAPI files into the frontend repo (ADR-0009 item 3): rejected by the founder.
- Buf Schema Registry: cleanest workflow, but a third-party account, and private modules are a paid plan.
- Shared proto repository as a git submodule: no registry, but manual submodule updates.
- gRPC between backend services: no service-to-service calls exist in the modular monolith.
