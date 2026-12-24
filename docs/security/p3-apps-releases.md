# P3 apps, releases and CLI: security and test note

Applies ADR-0004, ADR-0010 and ADR-0012.

| Threat | Control | Test |
|---|---|---|
| Cross-tenant read or write of apps, runtimes, releases | Forced RLS on every new table; `withMember` gate for RPC; API tokens act only for their own organization | Integration: two organizations, every RPC and REST route with the other org's IDs answers NotFound |
| A release pointing at another app's, platform's or org's runtime | Composite foreign key `(org_id, app_id, platform, runtime_id)` | Integration: direct SQL insert is refused; REST with mismatched platform is refused |
| Forged or stale fingerprint | Server validates the inputs and recomputes the fingerprint; never stores a client hash | Unit: canonical bytes, golden fingerprints; integration: a sent fingerprint is ignored |
| Changing a registered runtime or release | No UPDATE or DELETE grants on `runtimes` and `releases` | Integration: privilege test |
| Over-privileged tokens | New scopes `apps:read`, `releases:write`; REST routes check scope; tokens stay org-bound | Integration: a token without the scope gets 403 |
| Over-privileged members | `apps.manage` (owner, admin) in the role matrix; members can't register releases in P3 | Unit: exhaustive matrix test; integration: a member's RPC has no release write |
| Unsupported or Expo projects | CLI refuses; server validation rejects non-supported framework, engine, architecture or RN line | Unit and integration |
| Token leaks from the CLI | Config file mode 0600; `PATCHPILOT_TOKEN` for CI; tokens never printed (masked to the prefix) | CLI unit tests |
| CLI talking to a spoofed server | https required except for loopback addresses; normal certificate validation | CLI unit test |
| Protected production channel | Created protected; no API changes or deletes it | Integration |
| Audit | Every create and registration writes an IDs-only audit event | Integration |
