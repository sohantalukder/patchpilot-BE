# PatchPilot Insights: what is missing and what to add

Research date 2026-12-30. Read-only review of patchpilot-FE and patchpilot-BE, plus vendor and regulator sources (listed at the end). No files in either repo were changed.

## Summary

The founder says the charts are "not fully visible", with locations, installations and other details missing. Two different problems are mixed in that complaint.

1. **Display problems in charts that already exist.** Values show only for the hovered day, and touch screens have no hover. Axes carry three labels each. The "by update" view keeps the top 3 updates. Bar labels are cut off with no way to read them in full. The heatmap scrolls sideways on phones. The "Daily active" figure shows today, which is a partial UTC day. All of these are frontend fixes and need no new data.
2. **Dimensions that are missing.** PatchPilot stores OS version, SDK version, channel, failure reasons and update ID on every raw event, but no rollup or Insights chart uses OS version, SDK version, channel or failure reasons. Country, device model, locale and app version per event are not collected at all. ADR-0017 §1 and its 2026-12-27 amendment exclude device model and IP address from `/v1/events` on purpose.

Every comparable product (Play Console, App Store Connect, Firebase, Sentry, Expo, Shorebird) shows adoption per release over time, an OS version split and a country split. PatchPilot has none of these three in Insights.

Country is the only item on the list that needs a new founder decision, because it reverses a line in ADR-0017. ADR-0036 already chose a DB-IP local file and approved a GeoIP reader for app monitoring, so the dependency and the database choice are settled. What is open is whether `/v1/events` may look up the client address once at ingest and keep only the country.

## 1. What exists today

### Frontend

`src/customer/app/orgs/[orgId]/apps/[appId]/insights/app-insights.tsx` renders, top to bottom:

| Block | Data | Chart |
|---|---|---|
| Range bar: 7d/30d/90d/12m/custom, compare with the period before, split Total/Platform/Update | plan's `retainedDays` | controls |
| Four figures: daily, weekly and monthly active, new installations, each with % change | `GetAppUsage.points`, `GetAppInsights.reach` | text |
| Active installations: daily, weekly, monthly or new; daily can split by platform or update | same | `LineChart` |
| Delivery: downloaded, failed %, rolled back %; downloaded and failed per day | `GetAppInsights.delivery` (funnel summed over updates) | `LineChart` |
| Versions in use: installations per native build on the last day with reports, top 8 | `runtimes`, `runtimePoints` | `BarList` |
| Best time to release: app starts by weekday and hour, last 28 days | `hours` | `WeekHourHeatmap` |

Elsewhere:
- The org home `usage-panel.tsx` shows activations this month against the plan limit, a running-total line with a dashed limit line, and activations per app (top 5 plus the rest).
- `fleet-strip.tsx` shows `DailyColumns` of active installations over the last 30 days on the app page.
- On each update page, `update-health.tsx` shows **funnel totals only** as a `BarList` (downloaded, started, healthy, rolled back), even though `GetUpdateHealth` returns daily points per platform.
- `update-problems.tsx` lists installations by problem, then a paged table showing platform, OS version, channel, build, SDK version, problem and last seen.

Chart components are in `src/ui/charts/`: `line-chart.tsx`, `bar-list.tsx`, `daily-columns.tsx` and `week-hour-heatmap.tsx`.

### Backend

`proto/customer/v1/analytics.proto`, service `Analytics`:
- `GetAppUsage` returns `UsagePoint{day, platform, update_id, installations}`.
- `GetAppInsights` returns `delivery` (`FunnelPoint` by day and platform), `runtimes` with `runtime_points`, `reach`, `hours`, `compute_time` and `retained_days`.
- `GetUpdateHealth` returns one update's `FunnelPoint`s.
- `GetUpdateProblems`, `ListProblemDevices` and `GetInstallationTimeline` read raw events through the `update_device_status` view.
- `ListSilentApps` and `DeleteInstallationData`.

Tables:

| Table | Migration | Grain | Retention |
|---|---|---|---|
| `device_events` (raw) | 00011, +00038 | event: installation_id, platform, runtime_id, channel, type, update_id, error, occurred_at, received_at, os_version, sdk_version | 90 days |
| `telemetry_daily_installs` | 00011 | app, day, platform, update_id | kept |
| `telemetry_daily_funnel` | 00011 | app, update, day, platform: downloaded, download_failed, started, healthy, rolled_back | kept |
| `telemetry_daily_runtimes` | 00034 | app, day, runtime (+platform) | kept |
| `update_device_status` (view) | 00035 | installation and update state, from raw events | follows raw |
| `telemetry_installations` (SHA-256 of ID, first_day), `telemetry_daily_reach` | 00036 | app, day: active_7d, active_28d, new | kept |
| `telemetry_hourly_sessions` | 00037 | app, day, hour | 8 weeks |

An event batch (`api/delivery.v1.yaml`, `EventBatch`) carries protocol, organizationId, appId, platform, runtimeId, channel, installationId, and the optional osVersion (major.minor) and sdkVersion. Each event has an id, a type, a time, an optional updateId, and an optional error from a fixed enum: digest, storage, url, parse, network, unhealthy, files_changed. Unknown fields are refused.

The delivery API already reads the client address for rate limits (`ratelimit.ClientIP` with trusted proxies in `internal/transport/delivery/mount.go`), but never stores it. The repo has no GeoIP code yet.

### Collected but not charted

| Field | Stored where | Where it shows today | Gap |
|---|---|---|---|
| OS version (major.minor) | `device_events.os_version`, 90 days | failed-devices table, CSV, timeline | No distribution chart and no rollup, so the data disappears after 90 days |
| SDK version | `device_events.sdk_version` | same | No distribution chart. This matters for knowing who can still receive new protocol features |
| Channel | `device_events.channel` | failed-devices table | No split anywhere; rollups drop it |
| Failure and rollback reasons | `device_events.error`; `update_device_status` | per update only (Problems) | No app-wide trend of reasons over time; Delivery shows only one "failed" line |
| Funnel stages started / healthy | `telemetry_daily_funnel` | update page totals | No adoption-over-time or per-day funnel chart; app Delivery chart ignores started, healthy and rolled back |
| Per-update daily points by platform | `GetUpdateHealth.points` | summed into totals | No line per day and no platform split on the update page |
| Update ID per day | `telemetry_daily_installs` | top 3 lines in "by update" view | No adoption %, no table of every update, no "latest update reached X% of active" |
| Platform per day | rollups | split view only | No platform share figure or chart in its own right |
| Runtime → store versions | `runtimes`, `telemetry_daily_runtimes` | top 8 bars on one day | No trend over time, and labels cut off |

### Not collected at all

- **Country or region.** Excluded by ADR-0017 §1: "no … IP address", "the server stores no client address".
- **Device model.** Excluded by ADR-0017 and its slice-6 amendment, because together with the OS version it could single out a person. ADR-0036 allows it on the separate monitoring channel only.
- **Locale or language.** Not in the batch.
- **App version per event.** Only derivable through runtime → store versions, and one runtime can map to several versions. The store check sends `installedVersion`, but events do not.
- **Crash-free rate.** OTA events have only `update_rolled_back:unhealthy`. Crash data is planned under ADR-0036 (app monitoring, not built yet; A0 contract only).
- **Retention cohorts (day-N).** Not computed. `telemetry_installations.first_day` could support them.

## 2. Display problems in the current charts

These are probably what "not fully visible" means. Each item cites the source line.

1. **Values appear only on hover.** `LineChart` shows numbers only in the legend row, for the hovered or focused day and the latest day otherwise. Day cells handle only `onMouseEnter` and `onFocus`. There is no pointer or touch handler, so on a phone a tap usually does nothing and only the last day is readable. `DailyColumns` and `WeekHourHeatmap` work the same way.
2. **Today is a partial day, and it is shown as the headline.** Presets end on `today` (`lastPeriod(days, today)`), so the "Daily active" figure is `active.at(-1)`: today's partial UTC count. It is compared with the last full day of the previous period, so it usually shows a large drop. The legend readout also defaults to today. Every line ends in a dip.
3. **Axes are sparse.** The y axis has three ticks (max, half, 0) and the x axis three dates (first, middle, last). Neither axis has a unit or title. For 90 days and 12 months, months cannot be read. Points have no markers, so sparse data looks like straight lines.
4. **Data is cut to the top N with no way to see the rest.**
   - "By update" keeps the 3 most-run updates, then Store build and "Other updates".
   - Versions in use keeps 8 rows.
   - The org usage panel keeps the top 5 apps.
   - None of them offers "show all" or a table view. The full values exist only in a screen-reader table.
5. **Labels are truncated.** `BarList` labels use `truncate`. A version label such as `Android · 1.4.0, 1.3.2, 1.3.1… · React Native 0.76.5` is cut on narrow cards, and there is no `title` or wrap.
6. **The heatmap scrolls sideways on phones.** It has `min-w-[480px]` inside `overflow-x-auto`, so at 390 px part of the week is off screen.
7. **Bar scale bug in the usage panel.** `BarList of={top[0].activations}` sets the scale. When "Other apps" adds up to more than the top app, that bar's width passes 100%.
8. **The dashed limit line flattens the usage chart.** The running-total line shares an axis with the plan limit, so early in the month the real line sits near zero.
9. **Delivery hides most of the funnel.** It plots downloaded and failed per day. Started, healthy and rolled back are shown only as period totals.
10. **The update page has no time axis.** Adoption of a single update cannot be followed day by day, which is the main chart in Sentry, Shorebird and CodePush.
11. **Empty states are unclear.** Versions in use says "counted from the last 90 days … onward". Reach is absent before 2026-12-27, so the weekly and monthly lines show 0 rather than "no data" for older days.

## 3. What other products show (primary sources)

| Product | Dimensions | Metrics relevant to OTA |
|---|---|---|
| Expo EAS Update / Insights | platform, app (store) version, update ID, channel | unique devices that downloaded each update, download time (median, P90), first downloaded; usage over time by platform and app version. `eas update:insights` reportedly adds launches, failed launches, crash rate and unique users per update (third-party source only) |
| Shorebird Mission Control | platform, release, patch | patch installs, patch coverage (share of fleet on the fix), version adoption across releases, DAU/MAU per platform, activity heatmap; install failures "coming soon" |
| App Center CodePush (retired 2025-03-31) | release, deployment (channel) | active, total, pending (downloaded, not installed), rollbacks, rollout % |
| Firebase Crashlytics / GA4 | country, region, city, device model, OS version, app version, language | crash-free users and sessions, filtered by build and Play track |
| Sentry Release Health | release, environment | crash-free sessions and users, active sessions and users, adoption % (sessions and users, 24h) with Adopted / Low / Replaced stages, adoption over time with one line per release |
| Google Play Console | Android version, device, country/region, language, carrier, form factor, app version | install base, acquisitions and losses, DAU/MAU, 1/7/28-day retention, crashes and ANRs |
| App Store Connect | app version, device, platform (OS) version, territory (from billing address, not IP) | installs, sessions, active devices, crashes, day-N retention |

The common set is adoption of each release over time (as % of active), an OS version split, a country split, app version, platform, and failures or rollbacks per release. Device model and locale are near universal in store consoles and general analytics, but OTA vendors (Expo, Shorebird, CodePush) mostly do without them. PatchPilot's scope sits closer to the OTA vendors, so country and OS matter more than device model.

## 4. Country without keeping IP addresses

### How vendors do it

- **Google Analytics (EU traffic):** the IP is used "solely for geo-location data derivation before being immediately discarded", on EU servers, and never logged.
- **Plausible:** looks the IP up at ingest (MaxMind now, DB-IP earlier), keeps country, region and city, and discards the IP. The IP enters only a daily salted hash, and the salt is deleted every 24 h.
- **Fathom:** derives location during request processing. Event records have no IP field.
- **PostHog:** "Discard client IP data" still lets the GeoIP transform read the IP before it is dropped.
- **Sentry:** extracts geo from the IP even when IP storage is off. Removing geo takes a scrubbing rule.

The pattern is the same everywhere: resolve the IP in memory at ingest, store the country code, and never write the IP to disk or logs.

For PatchPilot this fits in the `/v1/events` handler. It already resolves `ClientIP` for rate limiting. It would look the address up in an in-memory MMDB, pass `country` to the insert, and drop the address. ADR-0022's request log for delivery-api in production defaults to `metadata`, and that log is already described as IP-free, so nothing new reaches the ops tables.

### GeoIP databases

| Database | License and terms | Updates | Format | Notes |
|---|---|---|---|---|
| DB-IP IP to Country Lite | CC BY 4.0. Attribution required; web pages that show or use the results need a link: "IP Geolocation by DB-IP" → db-ip.com | monthly | MMDB 8 MB, CSV | No account. No share-alike. Accuracy index 81 (paid version 93). **Already chosen in ADR-0036 §23.** |
| MaxMind GeoLite2 Country | GeoLite EULA: account and license key, 30 downloads a day, internal business use, attribution ("includes GeoLite Data created by MaxMind"), must delete old copies within 30 days of a new release, third-party disclosure restricted, MaxMind may start charging | twice weekly | MMDB | Strictest terms. Fine technically, but the EULA adds obligations |
| IPinfo Lite | CC BY-SA 4.0, commercial use allowed, attribution ("IP address data is powered by IPinfo"), unlimited | daily | MMDB, CSV, JSON, Parquet | Country, continent and ASN. Share-alike applies if the database or a derivative is redistributed |
| IP2Location LITE DB1 | CC BY-SA 4.0, attribution, free account | no promised cadence | CSV, BIN, MMDB | Same share-alike caveat |

**Go libraries.** `github.com/oschwald/maxminddb-golang/v2` (ISC) reads any MMDB file (DB-IP, IPinfo, IP2Location, MaxMind) through `Lookup(netip.Addr).Decode`. `geoip2-golang/v2` reads only MaxMind database types. `ip2location-go/v9` reads IP2Location BIN files.

**Recommendation.** Use DB-IP Country Lite through `maxminddb-golang/v2`. ADR-0036 already picked it, its license has no share-alike and needs no account, and the reader also takes IPinfo Lite if accuracy turns out poor. Put the attribution link once on the Insights country panel and in the docs. Refresh the file monthly; a host timer can fetch it, or the image can be rebuilt.

**Accuracy.** Country level is the reliable tier. VPNs, iCloud Private Relay and carrier or datacenter egress put some devices in the wrong country. Show "Unknown" for misses and consider an "anonymised or relay" bucket.

### Privacy

- **The IP itself.** An IP address is personal data for anyone with legal means to identify the person behind it (CJEU Breyer, C-582/14). Looking it up at ingest is processing even if it is never stored. It needs a lawful basis (legitimate interest of the customer, the app developer, as controller) and a mention in the app's privacy notice (Art. 13). PatchPilot acts as processor under its DPA.
- **The stored country.** Pseudonymised data can fall outside "personal data" for a recipient without reasonable means to re-identify (CJEU EDPS v SRB, C-413/23 P, 2025), but the controller's own duty to inform is judged at collection. The EDPB's 2025 pseudonymisation guidelines take a broader view and are being revised.
- **Where it is stored matters.** A country code kept on a raw event next to a stable installation ID is still pseudonymous personal data. Daily counts per (app, day, country) with no installation ID are close to anonymous, especially if small cells are suppressed.
- **CNIL** (France) exempts audience measurement from consent when, among other conditions, IP-based location goes no finer than city level and the IP is truncated; reports are aggregated and rounded to the nearest 10 so that no combination of filters singles out a user; the provider is a processor that does not reuse the data; and there is an opt-out. A country-only rollup with a minimum cell size fits this.
- **Store labels change for customers.**
  - Apple: data counts as "collected" when kept longer than it takes to serve the request. Coarse location derived from IP must be declared when stored, and SDK data counts as the app's.
  - Google Play: "Approximate location that is inferred, such as via IP address" must be disclosed in Data safety.
  - So the SDK docs must tell customers to declare Coarse / Approximate location, not linked to identity, used for Analytics.
- **Interaction with ADR-0022 and ADR-0017.** ADR-0022 is about PatchPilot's own ops logs. They are IP-free, and nothing changes there as long as the country lookup happens in the handler and the address is never logged. ADR-0017 §1 ("no … IP address in an event … The server stores no client address") stays true for the address, but adding a derived country is a change to the telemetry data class. It needs an ADR-0017 amendment, a note in ADR-0007 §6, SDK README and privacy-label docs, and a founder decision.
- **Children's apps.** ADR-0036 §28 adds a per-app children's switch that forces location off. The same switch should apply here.

### Suggested design if the founder approves

- Look up at ingest in delivery-api: `country char(2)`, NULL when unknown. The address never leaves memory.
- **Option A (lowest risk):** do not store country on `device_events`. Count it into `telemetry_daily_countries(org, app, day, platform, country, installs)` directly at ingest (approximate, may double count), or…
- **Option B (simplest correct):** store `country` on `device_events`, which is kept 90 days next to the installation ID, so it is pseudonymous. The worker rolls it up into `telemetry_daily_countries` like the runtimes rollup, counting each installation once a day under its last session's country. The rollup holds no IDs and is kept.
- Option B matches existing patterns (00034, 00038) and keeps recompute idempotent. Its cost is that the raw table gains a location column for 90 days.
- **Console:** a top-N table with a bar per country, plus "Unknown" and "Other". A choropleth map only later; maps hide small countries and need a geodata bundle. Suppress or round cells below 10 installations.
- **Per-app setting:** "Record country" on by default or off by default (decision). It is forced off by the children's switch.

## 5. Prioritized gap list

Effort: S is under a day, M is 1 to 3 days, L is more than 3 days. "Privacy" is the change compared with today.

| # | Item | Data exists? | Backend change | Privacy | Effort |
|---|---|---|---|---|---|
| 1 | **Make values readable everywhere:** tap/pointer handling on LineChart, DailyColumns and heatmap cells (pointer events plus a pinned readout); value labels on bars; a "Show table" toggle that reveals the existing sr-only table visually | yes | none | none | S |
| 2 | **Stop treating today as a full day:** end presets on yesterday or mark today as "so far", base the "Daily active" figure and readout default on the last full day, and draw today's segment dashed | yes | none | none | S |
| 3 | **Better axes:** 4 to 5 y ticks, month or week ticks on the x axis for 90d and 12m, point markers when data is sparse, units in the label | yes | none | none | S |
| 4 | **No silent top-N:** "Show all" or a full table for updates, versions and apps; wrap or add `title` to truncated labels; fix the usage bar scale (`of` = max of all rows) | yes | none | none | S |
| 5 | **Mobile layout:** heatmap fits 390 px (6 four-hour blocks, or rotate to 24 rows × 7 columns on small screens); check every card at 390 px | yes | none | none | S |
| 6 | **Adoption of each update over time** (% of daily active on update X), as a line per recent update plus a table of every update with peak and current share, reach in days to 50/90%, rollbacks. On the update page, a daily line of downloaded / started / healthy / rolled back by platform | yes (`telemetry_daily_installs`, `GetUpdateHealth.points`) | none | none | M |
| 7 | **Platform split figure:** Android vs iOS share of active as a figure and a 100%-stacked trend | yes | none | none | S |
| 8 | **Full delivery funnel per day:** started, healthy, rolled back lines (or a stacked view) and rates with the min-sample rule | yes (`delivery`) | none | none | S |
| 9 | **Failure and rollback reasons trend** (app-wide, by error code per day), linking to each update's Problems | raw only (90 d) | add `download_failed` and `rolled_back` by error to a rollup, e.g. `telemetry_daily_errors(app, day, platform, update, error, installs)` + RPC field | none (fixed enum) | M |
| 10 | **OS version distribution** (current day bar list per platform plus a trend of top versions) | raw only (90 d, SDK ≥ 0.2.0) | rollup `telemetry_daily_os(app, day, platform, os_version, installs)` with NULL as "not reported", + `GetAppInsights.os_points` | none (already collected) | M |
| 11 | **SDK version distribution** (and the share on versions older than X) | raw only | same pattern `telemetry_daily_sdk` (or one generic `telemetry_daily_dimension(app, day, platform, dim, value, installs)` covering OS, SDK and channel) | none | M (S if combined with #10) |
| 12 | **Channel split** of active installations and adoption | raw only | add channel to the dimension rollup | none | S with #11 |
| 13 | **Versions in use over time** (store version trend, not just one day) | yes (`telemetry_daily_runtimes`) | none | none | S |
| 14 | **Country table** (top countries, Unknown, Other; map later) | **no** | ADR amendment, DB-IP file and refresh, lookup in `/v1/events`, `device_events.country` + `telemetry_daily_countries`, RPC field, attribution, per-app switch, SDK and privacy-label docs | **new**: IP processed at ingest, coarse location stored (pseudonymous for 90 days, aggregated after) | L |
| 15 | **App version per event** (exact, not via runtime) | no | optional `appVersion` in `EventBatch` (store check already validates the same pattern), column, rollup | low | M |
| 16 | **Day-N retention cohorts** (1/7/28-day) | partly (`telemetry_installations.first_day` + raw sessions, 90 d) | worker rollup by cohort day | none new | M |
| 17 | **Locale / language** | no | new batch field, rollup | low to medium | M; only if customers ask |
| 18 | **Device model** | no | reverses the ADR-0017 slice-6 decision; better left to ADR-0036 monitoring | medium (fingerprinting with OS) | not recommended for `/v1/events` |
| 19 | **Crash-free rate per update** | no | comes with ADR-0036 monitoring (Release 2) | per ADR-0036 | L, out of Insights scope |

A sensible order:
1. Items 1 to 5 together: one frontend slice that fixes "not fully visible".
2. Items 6 to 8 and 13, which use data PatchPilot already has.
3. Items 9 to 12 as one backend rollup slice, since the OS, SDK and channel values are already stored.
4. Item 14 after the founder decides.

Items 10 to 12 lose history every day they wait, because raw events are deleted after 90 days and the rollup can only backfill from what is left. Marking the 90-day window dirty in the migration, as 00034 did, recovers that much.

## 6. Founder decisions needed

1. **Collect country?** Yes means `/v1/events` looks up the client address in memory at ingest and stores an ISO country code. This amends ADR-0017 §1, adds a coarse-location line to ADR-0007 §6, and changes the privacy labels customers must declare (Apple Coarse Location, Play Approximate location).
2. **If yes, where the country is stored.** Option B (on raw events for 90 days, rolled up after) is the recommendation. Option A (rollup only) is more private but approximate.
3. **Default for each app:** country recording on or off by default. In both cases the children's-app switch forces it off.
4. **Database:** DB-IP Country Lite (CC BY 4.0, matches ADR-0036) with a visible attribution link, or IPinfo Lite (daily updates, CC BY-SA).
5. **Small-cell rule:** hide or round country, OS and SDK counts below 10 installations (follows CNIL).
6. **App version in events** (item 15) and **locale** (item 17): add now or wait for demand.
7. **Device model:** confirm it stays out of OTA telemetry and lives only in monitoring (ADR-0036).
8. **"Today" in charts:** end ranges on yesterday, or show today as partial.

## Sources

Products:
- Expo EAS Update observe: https://docs.expo.dev/eas/observe/eas-update.md
- Expo EAS Insights app usage: https://docs.expo.dev/eas-insights/app-usage.md
- `eas update:insights` (third-party description, unofficial): https://raw.githubusercontent.com/sickn33/antigravity-awesome-skills/main/skills/eas-update-insights/SKILL.md
- Shorebird Mission Control: https://shorebird.dev/blog/introducing-mission-control
- Shorebird docs: https://docs.shorebird.dev/llms-full.txt
- App Center CodePush UI: https://learn.microsoft.com/en-us/appcenter/distribution/codepush/using-ui
- CodePush analytics terms (Codemagic): https://docs.codemagic.io/rn-codepush/codepush-analytics/
- CodePush retirement: https://github.com/Microsoft/react-native-code-push
- Firebase crash-free metrics: https://firebase.google.com/docs/crashlytics/crash-free-metrics
- GA4 automatic dimensions: https://support.google.com/analytics/answer/9143382
- GA4 EU data and IP handling: https://support.google.com/analytics/answer/12017362
- Sentry release health: https://docs.sentry.io/product/releases/health/
- Sentry server-side scrubbing: https://docs.sentry.io/security-legal-pii/scrubbing/server-side-scrubbing/
- Sentry React Native data collected: https://docs.sentry.io/platforms/react-native/data-management/data-collected/
- Google Play Console statistics: https://support.google.com/googleplay/android-developer/answer/139628
- App Store Connect filters and dimensions: https://developer.apple.com/help/app-store-connect-analytics/reference/filters-and-dimensions/
- App Store Connect retention: https://developer.apple.com/help/app-store-connect-analytics/engagement/app-retention/

Country without IP:
- Plausible countries: https://plausible.io/docs/countries
- Plausible countries (older docs): https://plausible.github.io/docs/countries
- Plausible data policy: https://plausible.io/data-policy
- Plausible proxy/datacenter discussion: https://github.com/plausible/analytics/discussions/1611
- Fathom data: https://usefathom.com/data
- PostHog data storage: https://posthog.com/docs/privacy/data-storage.md

GeoIP:
- DB-IP Country Lite: https://db-ip.com/db/download/ip-to-country-lite
- MaxMind GeoLite EULA: https://www.maxmind.com/en/geolite2/eula
- MaxMind GeoLite free data: https://dev.maxmind.com/geoip/geolite2-free-geolocation-data/
- MaxMind accuracy: https://support.maxmind.com/knowledge-base/articles/maxmind-geolocation-accuracy
- IPinfo Lite: https://ipinfo.io/lite
- IPinfo Lite launch: https://www.businesswire.com/news/home/20250506409714/en
- IP2Location LITE terms: https://lite.ip2location.com/terms-of-use
- IP2Location LITE: https://lite.ip2location.com/
- IP2Location commercial use: https://blog.ip2location.com/?p=5634
- maxminddb-golang: https://github.com/oschwald/maxminddb-golang
- geoip2-golang: https://github.com/oschwald/geoip2-golang
- ip2location-go: https://github.com/ip2location/ip2location-go

Privacy:
- CJEU Breyer C-582/14 press release: https://curia.europa.eu/jcms/upload/docs/application/pdf/2016-10/cp160112en.pdf
- CJEU EDPS v SRB C-413/23 P: https://eur-lex.europa.eu/case/EN/C_413_23_P
- Clifford Chance on EDPS v SRB: https://www.cliffordchance.com/insights/resources/blogs/talking-tech/en/articles/2025/09/pseudonymized-data-after-edps-v-srb.html
- EDPB pseudonymisation guidelines: https://edpb.europa.eu/news/news/2025/edpb-adopts-pseudonymisation-guidelines-and-paves-way-improve-cooperation_en
- EDPB stakeholder discussion paper (Dec 2025): https://www.edpb.europa.eu/system/files/2025-12/stakeholder-event-20251212-discussion-paper_en.pdf
- CNIL audience measurement self-assessment (Jul 2025): https://cnil.fr/sites/default/files/2025-07/outil_d_auto-evaluation_mesure_d_audience.pdf
- CNIL audience measurement solutions: https://www.cnil.fr/fr/cookies-solutions-pour-les-outils-de-mesure-daudience
- Apple app privacy details: https://developer.apple.com/app-store/app-privacy-details/
- Google Play Data safety: https://support.google.com/googleplay/android-developer/answer/10787469

Repo files read:
- `patchpilot-FE/src/customer/app/orgs/[orgId]/apps/[appId]/insights/{app-insights.tsx,insights-rules.ts,range-bar.tsx}`
- `patchpilot-FE/src/ui/charts/*`
- `patchpilot-FE/src/customer/app/orgs/[orgId]/usage-panel.tsx`
- `patchpilot-FE/src/customer/app/orgs/[orgId]/apps/[appId]/fleet-strip.tsx`
- `patchpilot-FE/src/customer/app/orgs/[orgId]/apps/[appId]/updates/[updateId]/{update-health,update-problems}.tsx`
- `patchpilot-BE/proto/customer/v1/analytics.proto`
- `patchpilot-BE/db/migrations/00011, 00034–00038`
- `patchpilot-BE/api/delivery.v1.yaml`
- `patchpilot-BE/docs/adr/0007, 0017, 0022, 0036`
- `patchpilot-BE/docs/PROGRESS.md` (P12 insights slices 1–6)
