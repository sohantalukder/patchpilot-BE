# Store policy and licensing review

Status: Task list (P0). Nothing here is a legal opinion or proof of compliance. A qualified reviewer should sign off on the policy items before any production delivery.

## Store policy assessment tasks

| # | Task | Source | Due | Status |
|---|---|---|---|---|
| SP1 | Read current App Review Guideline 2.5.2 and record the exact text and date | developer.apple.com/app-store/review/guidelines | before P6 | NOT STARTED |
| SP2 | Find the current interpreted-code clause in the Apple Developer Program License Agreement and record section number, text and date | Apple DPLA | before P6 | NOT STARTED |
| SP3 | Read Google Play Device and Network Abuse policy, record the interpreter/VM exception text and date | support.google.com/googleplay/android-developer/answer/16559646 | before P6 | NOT STARTED |
| SP4 | Decide whether Hermes bytecode updates fall under the interpreted-code allowances on both stores; get independent review | SP1–SP3 | before P6 gate | NOT STARTED |
| SP5 | Write the customer attestation text (no change of primary purpose, no features inconsistent with review, no review bypass) | ADR-0001 | P5 | NOT STARTED |
| SP6 | Review marketing and docs copy for prohibited claims (review bypass, unhackable, compliant, production-ready, framework parity) | CLAUDE.md | every release | NOT STARTED |
| SP7 | Flutter Dart code OTA policy viability | P11 | P11 | NOT STARTED |
| SP8 | Re-check all of the above before P12 launch | | P12 | NOT STARTED |

## License inventory (to verify)

Licenses below are what we expect from upstream; P1 adds an automated license check (for example `go-licenses` for Go, `license-checker` or equivalent for npm) and replaces this table with its output.

| Component | Expected license | Concern |
|---|---|---|
| chi, pgx, sqlc, goose, cobra, go-redis | MIT / Apache-2.0 / BSD | none expected |
| River | MPL-2.0 | file-level copyleft; fine as an unmodified dependency, record it |
| oapi-codegen, go-oidc, go-tuf, OpenTelemetry | Apache-2.0 | none expected |
| PostgreSQL | PostgreSQL License | none |
| Redis 8 | tri-license including AGPLv3 and RSALv2/SSPLv1 | managed Redis is the provider's concern; for local images consider Valkey (BSD-3) |
| Keycloak (local IdP) | Apache-2.0 | dev only |
| Garage (if chosen as local S3) | AGPL-3.0 | dev only, never shipped |
| Next.js, React, Tailwind, TanStack Query, shadcn/ui, Recharts | MIT | none expected |
| React Native, Hermes | MIT | none expected |
| Flutter engine and Dart SDK | BSD-3 | P11 needs a per-file audit of any engine or compiler code reused |
| Shorebird | research reference only | no code reuse without a per-file license audit |

Trademark: "PatchPilot" is a working name and not cleared. A trademark search is needed before any public launch or domain purchase.

## Fixing vulnerable dependencies (P12)

ASVS V15.1.1. `make security` (backend) and the frontend CI scan every lockfile with osv-scanner on each push; Dependabot-style alerts on GitHub add to that. When a scan or advisory reports a vulnerability in a dependency that ships (Go modules, npm packages in the apps, container base images, SDK dependencies):

| Severity (CVSS or the advisory's rating) | Fix or mitigate within |
|---|---|
| Critical, or exploited in the wild | 2 days |
| High | 7 days |
| Medium | 30 days |
| Low | next planned release |

"Mitigate" means the vulnerable code path is shown to be unreachable (recorded here with the reason) or blocked by configuration. A dependency with no fix in time is replaced or removed. Development-only tools follow the same table at one step lower severity.
