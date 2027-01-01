# ADR-0042: Event contexts, step levels, SDK integrations and build packages

Status: accepted for review, 2027-01-01. Phase U2 of `docs/plans/sentry-ui-parity.md`.

## Context

The U1 issue page has places for what Sentry shows with each event: culture, accessibility and runtime details, a fuller device, breadcrumb levels and navigation, the SDK's integrations and the app's packages. The SDKs don't send these yet. monitor-v1 accepts only members it knows and checks each one, so every new field must be named, typed and limited in the spec before an SDK sends it.

## Decision

1. **Contexts** are a new optional `contexts` member of an error: up to five known groups (`app`, `os`, `culture`, `accessibility`, `runtime`), each with listed members and a kind and limit per member. Like `state`, an unknown group, an unknown member or a member of the wrong kind is dropped and the record stays valid, so a newer SDK never loses errors on an older server.
2. **Accessibility** settings (font scale, bold text, reduced motion, high contrast, inverted colours, screen reader) are sent only when the app passes `accessibilityContext: true` to `start`. Screen-reader use says something about a person's health, so the app decides.
3. **Device** gains known members: `osBuild`, `kernelVersion`, `thermalState`, `screenDensity`, `processorCount`, `memoryTotalBytes` and `simulator`. They stay at batch level, where the device already is.
4. **Steps** may carry a `level` (`debug`, `info`, `warning`, `error`). A `screen` step may name the screen it came `from`. Two step types are added: `orientation` and `device` (battery low, power connected and disconnected, thermal warning).
5. **Integrations** are a list in the batch's `sdk` member, up to 32 names. The decoder copies them onto each error record as `sdkIntegrations`; a record that carries them itself is refused, like `grouping`.
6. **Packages** come from the CLI, not from devices: `patchpilot monitor packages` reads the app's lockfile at build time and uploads the names and versions for one app version and build, with an API token. A device can't prove which build it runs, so a list sent from devices could be faked by anyone holding the app's IDs. The issue page shows the list for the event's version and build.

## Options not taken

- An open `contexts` map like Sentry's: it would let an app send anything, including personal data, in a field the console then shows to every member. Known members only.
- Packages sent by the SDK once per build: untrusted, and it would need a build step in every wrapper anyway to know the versions.
- Accessibility on by default: left to the app for the reason in 2.

## Consequences

- An older server drops unknown context groups and device members, but refuses a step with `level` or `from`, and with it the whole error: SDKs from U2 on need a server with U2. The hosted service is always updated before an SDK release; a self-hosted server must be updated first.
- Packages appear only for builds whose CI runs the new command.
- Each new member is one more thing the console shows as device input, as plain text.
