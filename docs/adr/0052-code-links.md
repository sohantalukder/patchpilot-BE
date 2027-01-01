# ADR-0052: Code links, release commits, suspect commits, ownership rules and tracker links

Status: accepted for review, 2027-01-01. Phase S7 of `docs/plans/sentry-parity.md`, built in the S-series run the founder asked for on 2027-01-01.

## Context

Sentry links frames to source, lists the commits of a release, names suspect commits, assigns issues by ownership rules and creates issues in trackers such as GitHub, GitLab and Jira. Its deeper integrations (commit sync, PR comments, two-way issue status) run through OAuth apps the vendor registers with each provider. Registering those apps and holding their credentials needs the founder's approval (CLAUDE.md), so this phase builds what works without any third-party credential on PatchPilot's side.

## Decision

1. **Code mappings.** Owners and admins write code mappings per app, audited, one a line: `<stack path prefix> => <repository URL> <branch>`, for example `lib/ => https://github.com/acme/shop main` or `com/acme/shop/ => https://gitlab.com/acme/android main app/src/main/java/com/acme/shop/`. The optional third value is the path in the repository the prefix stands for (default: the prefix itself). At most 20 mappings and 4 KiB. Repository URLs must be `https` on `github.com`, `gitlab.com` or `bitbucket.org`, or any other `https` host, which is treated as GitHub-style. The console builds "Open in repository" links for in-app frames whose file starts with a prefix; no request goes to the host.
2. **Release commits.** `patchpilot monitor commits --platform <p> --app-version <v> --app-build <b> [--since <ref>]` reads the customer's local git (`git log` from `--since`, default the previous tag, to `HEAD`), and uploads at most 500 commits, each `{ sha, author name, time, subject, files }`: a 40-character SHA, the author's name (never the email), the subject line (cleaned, at most 256 bytes) and at most 100 changed paths. It uses an API token that can upload symbols, like build packages. A new upload replaces the last for that version, build and platform. The release page lists them.
3. **Suspect commits.** For an issue, the console asks for suspect commits. The server takes the event's in-app frame files and the commits of the event's release (version, build and platform), and ranks each commit that changed one of those files by how high its frame is, newest first on ties. At most 5. The match compares paths by suffix: the frame path is matched against the commit path after applying the code mappings, or by file-name suffix when no mapping fits. This is a suggestion, labelled as one.
4. **Ownership rules.** Owners and admins write ownership rules per app, audited: `path:<glob> <email>` or `type:<exception type glob> <email>`, one a line, at most 50 rules and 4 KiB. The email must be a member's. The last rule that matches the top in-app frame's file or the exception type names the owner. The worker assigns a new issue to its owner when the app turns auto-assign on. The issue page shows the suggested owner either way, with the rule that matched. An assignment made by a rule shows in the activity as made by ownership rules.
5. **Tracker links.** The issue page creates a tracker issue by opening a prefilled link in the provider's own page: GitHub's and GitLab's new-issue page with a title and body, and Jira's create screen (`CreateIssueDetails!init.jspa`) with a summary and description. Owners and admins set at most 3 tracker targets per app, audited, one a line: `github <https repository URL>`, `gitlab <https project URL>` or `jira <https site URL> <project ID> <issue type ID>` (Jira's prefilled link needs the numeric IDs). Members who can triage (developers and up) link an issue to any `https` URL. Each link is kept with who linked it, shown on the issue, removable, and recorded in the activity. PatchPilot never reads or writes the tracker.

## Options not taken

- Linear: its prefilled new-issue link isn't documented well enough to rely on; a link to a Linear issue can still be added by hand.
- OAuth apps for GitHub, GitLab and Jira (commit sync, PR comments, status sync, creating issues by API): these need registered apps and stored customer tokens, which need approval. Left for a phase with that approval.
- Teams as owners: PatchPilot has no teams. Owners are members.
- Blame-based suspect commits: they need the repository's contents. File matches against release commits need only what the CLI sends.

## Consequences

- Suspect commits are as good as the uploaded commit list and the code mappings. With neither, the section says what to upload.
- Commit subjects and author names are customer data stored per release. They are deleted with the app and purged with the organization.
