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
| A slip or stolen session deleting an app (ADR-0040) | Owners only, exact name; 30 days to restore; database policies lock the app and every row with its `app_id` for the customer API meanwhile; delivery keeps serving | Integration `TestDeleteAppLocksRestoresAndPurges`: admin refused, wrong name refused, reads, edits and API tokens get not found, developers don't list it, restore by owner only, purge empties every app table |
| A new app table escaping the lock or the purge | `<table>_app_live` restrictive policy on every table with `app_id`; `purge_app` finds tables by column | Integration `TestEveryAppTableFollowsItsApp` |
| Purging one app deletes another app's files | Verified objects are kept when another app in the organization has the same hash | Integration: two apps with the same bundle; the shared object survives the purge |
| Editing an app to point elsewhere (ADR-0040) | `UpdateApp` owners and admins, audited; store IDs validated as at creation; slug fixed; no platform removal | Integration `TestUpdateApp`: developer refused, bad input refused, other organization not found |
