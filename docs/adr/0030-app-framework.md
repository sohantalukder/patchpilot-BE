# ADR-0030: Apps record their framework; code updates are refused for non-React Native apps

Status: Accepted 2026-12-26 (founder approved hiding the pages that don't apply).
Date: 2026-12-26

## Context

Code updates, releases and runtimes only work for bare React Native (Hermes bundles, ADR-0012, ADR-0014). Flutter, native (Kotlin/Swift) and Kotlin Multiplatform apps can only use Data (ADR-0028, ADR-0029). The console still showed Updates, Releases and Runtimes for every app, and the API accepted a runtime or an update for any app. `apps.framework` existed since P3 but only ever held `react_native_bare`.

## Decision

1. **`apps.framework` takes four values**: `react_native` (the default), `flutter`, `native` and `kotlin_multiplatform` (migration 00024). Existing apps were all bare React Native and become `react_native`. Rolling back records every app as `react_native_bare` again, since the old check allows nothing else.
2. **Contracts.** The RPC `App` has a `Framework` enum and `CreateAppRequest.framework`; unspecified means React Native, so older dashboards keep working. The REST `App.framework` enum changes from `react_native_bare` to the four new values. No released CLI checks this field.
3. **Changing it.** `SetAppFramework` lets owners and admins (`apps.manage`) change the framework, audited as `app.framework` like other app changes. Once an app has a runtime or an update it stays React Native: moving it away answers `failed_precondition`. The RPC updates the app row first and then checks for code, and registering code reads the framework `FOR SHARE`, so the two can't interleave.
4. **Server refusal.** Registering a runtime or a release, and drafting or validating an update, for an app whose framework is not `react_native` answers `409` problem+json with code `react_native_only` and a message pointing to Data. The RPC maps the same error to `failed_precondition`. Data endpoints stay open for every framework.
5. **Console.** The console hides Updates, Releases and Runtimes for non-React Native apps. Opening those URLs directly shows an empty state that links to Data instead of a 404. The server refusal is the control; hiding is a convenience.

## Options not taken

- **Infer the framework from the first upload.** Nothing tells the console what a new app is before its first CLI call, so the console would still show the wrong pages, and a mistaken upload would lock the app in.
- **Hide pages in the console only.** The CLI could still register runtimes for a Flutter app, and a later framework change would leave orphaned code.
