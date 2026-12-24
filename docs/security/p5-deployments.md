# P5 deployments, approvals and delivery: security and test note

Applies ADR-0005 and ADR-0015. Deployment documents are signed with the customer's deployment key in the CLI; PatchPilot holds no signing key. ADR-0005's independent review is still open and required before devices activate updates (P6). Nothing here makes a device usable yet.

| Threat (threat model ID) | Control | Test |
|---|---|---|
| Rollout the customer didn't sign or authorize (T09, T13) | Every published step verifies against the latest root's deployment role and channel scope; payload must be exactly the prepared bytes; devices verify again | Vectors in Go, Kotlin and Swift (wrong role, other tenant's key, channel not delegated, tampered); integration: 6 refused publishes, audited |
| Self-approval or approval of a different request (T15) | Approver must be owner, admin or approver; a different person from the requester (for a CLI request, the token's creator), enforced in code and by a CHECK constraint; must name the exact approval digest; tokens can't approve | Integration: requester, developer, wrong digest refused; SQL self-approval refused by the database |
| Approval with a stolen, long-lived session | Step-up: the approver's sign-in must be under 10 minutes old (`auth_time`), else FAILED_PRECONDITION and a forced fresh sign-in | Integration with an aged session; mutation check (step-up removed, test fails) |
| Rollout beyond what was approved | Approval binds a maximum rollout; steps above it are refused; going further needs a new deployment; no grant lets the API change the envelope | Integration; database guard on `max_basis_points`; mutation check |
| Replay or downgrade of deployment metadata (T10) | Target generation advances by exactly one per published step, under a row lock, guarded by a trigger and a unique index; devices refuse generations at or below their stored one; rollback and withdraw are new generations | Vectors (replayed, older generation); integration: discarded step can't publish, 4 concurrent publishes give exactly one winner, generations stop at 2^63-1 instead of wrapping |
| Freeze (T11) | Steps expire after 90 days; the server never serves an expired step or one under an expired root; resume requires an unexpired step and root | Integration (expired step not served, resume rules); vectors (expired, not yet valid) |
| Mix-and-match: content for another app, runtime or channel (T12) | Deployment and content both carry the target; devices check both and the content digest | Vectors (other runtime, other channel, other content); integration: wrong runtime gets no_update |
| Incompatible rollback | New content must read the data schemas the active content may have written | Integration: rollback to an older schema refused, compatible rollback served at a higher generation |
| Staff publishing (T04) | Staff API has no deployment routes; import test keeps tenancy code out of admin-api; keys are the customer's | Integration: REST and RPC deployment paths on the staff API answer 404 |
| Cross-tenant delivery or cache mix-up (T01, T16) | Delivery runs as `pp_delivery_api` with read-only grants inside the tenant context of the request; `no-store` on every answer; no shared cache | Integration: each tenant gets its own content, org/app mismatch and other runtime get no_update, delivery role can't write and sees nothing without tenant context |
| Device flood | Per-address (600/min) and per-installation (30/min) limits on Valkey, falling back to a halved in-process limit when Valkey is down | Unit test of the fallback; integration: 31st rapid check limited |
| Malformed or hostile check requests | Strict JSON, unknown fields rejected, 4 KiB body limit, protocol 1 only, patterns for channel and installation ID | Integration: 5 malformed requests refused; contract test |
| Rollout math disagreeing between server and device | One bucket function, specified with length prefixes, shared vectors across three languages | Unit: 100,000 installations (0% none, 100% all, monotonic growth, ±1% of target); integration: server answers match `signing.Bucket` for 400 installations |

Limitations:
- Every rollout step and refresh needs a CLI run with the deployment key; a delegated service key is a separate decision.
- Pause is enforced by the server only; a device that already downloaded content keeps it (by design).
- Anyone who knows an app's organization and app IDs can call the check and download signed content. Content is integrity-protected, not confidential.
- `store_update_available` (store minimum versions) is not implemented.
- Kotlin and Swift run the vectors locally (`make vectors`), not in CI.
