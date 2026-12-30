# P11 research: Flutter code push for PatchPilot

Date: 2026-12-30. Scope: desk research only (no code, no devices, no repo changes). Inputs: `IMPLEMENTATION_PLAN.md` (P11, §6.6, §14), `docs/plans/code-updates-flutter-and-native.md` (Track A/B), `docs/plans/flutter-code-push-spike.md` (A0), ADR-0001, ADR-0005, ADR-0014, `docs/compatibility-matrix.md`, `docs/security/policy-and-licensing-review.md` (SP7 open).

Everything below is cited to a primary source fetched on 2026-12-30 unless marked **unverified**.

---

## 0. Summary

- **Shorebird is the only production Flutter code-push system** we could find. It forks four repos: Flutter framework, engine (BSD-3, public), buildroot, and the **Dart SDK, whose fork is private**. The Dart fork holds the hard parts: the iOS interpreter, the "diff-friendly" compiler and the linker that keeps unchanged functions on the CPU. The Rust updater library and CLI are public under MIT/Apache-2.0.
- **Android vs iOS differ in Shorebird.** Android patches are a new AOT-compiled Dart program (native code, binary-diffed against the release). Only iOS (and Apple-silicon macOS) is interpreted and linked.
- **Upstream Dart now has an experimental bytecode interpreter for AOT ("Dart Dynamic Modules", BSD).** It is explicitly not production-ready, not shipped in the Flutter SDK, and **additive only**: it cannot replace an existing function. So it does not give Shorebird-style "patch any function", but it could support patches at seams the app declares in advance.
- **Store policy, current text:** Apple DPLA 3.3.1(B) allows downloaded *interpreted* code under three conditions; Guideline 2.5.2 is stricter on paper. Google Play bans downloading `.so` files and other executable code, with an exception for code running in a VM or interpreter with indirect API access. Downloading a new `libapp.so` (a Dart AOT snapshot) matches the literal ban. Shorebird relies on the "runs in the Dart VM" reading. We call it a **grey area that PatchPilot should not rely on**.
- **Recommendation:** do not build a Shorebird-style engine+Dart fork now. Ship Track B (`ui-v1`) as the Flutter answer. In parallel, run a short, device-light P11 lab on two low-maintenance code paths: (a) a signed **Dart bytecode "seam" module** using `dart_eval`/`flutter_eval` (pure Dart, BSD, no engine fork), and (b) an **evaluation of upstream Dart Dynamic Modules** as a future base. Revisit a full fork only if a funded engine/VM hire exists and the lab shows demand. "Integrate with Shorebird" is only viable as a coexistence/referral story: Shorebird has no self-hosting, uses its own RSA signing and its own delivery API, so it cannot sit behind our two-key trust model.

---

## 1. How existing Flutter code-push systems work

### 1.1 Shorebird (production, hosted SaaS)

**Components** (docs.shorebird.dev, System architecture):

| Fork / component | Change | Visibility / license |
|---|---|---|
| `flutter/flutter` (framework + tool; since late 2024 also the engine, see 1.5) | Points the `flutter` tool at Shorebird's engine, bundles `shorebird.yaml` | Public, BSD-3-Clause (`shorebirdtech/flutter`, branch `shorebird/dev`, contains `engine/`) |
| `flutter/engine` (pre-monorepo fork) | Links the Shorebird Updater (`libupdater.a`, Rust, C API) so the engine can load new code | Public, BSD-3-Clause. `shorebirdtech/engine` was **archived 2026-10-23** (read-only), consistent with the move to the monorepo |
| `flutter/buildroot` | Exposes updater symbols to `package:shorebird_code_push`, adds `libunwind` | Public |
| `dart-lang/sdk` | "Teaches Dart to run patched code in an interpreter while unmodified code still runs on the CPU" | **Private** per Shorebird's own architecture page |
| `shorebirdtech/updater` | Runtime library (unpack/apply patches), `patch` tooling, Dart bindings | Public, **MIT OR Apache-2.0** |
| `shorebirdtech/shorebird` (CLI etc.) | CLI, protocol, client | Public, **MIT OR Apache-2.0** |

**Mechanism.**
- **Android, Windows, Linux:** a patch "simply provides a new compiled version of your Dart code to run inside the Dart virtual machine". In practice that is a new AOT snapshot (machine code). The diff is not linked: Shorebird's performance page says Android/Linux/Windows patches "are not linked and have none" (no link percentage), so they run at full AOT speed.
- **iOS (and Apple-silicon macOS on newer versions):** "compiles to a modified format that is interpreted on the device". Two Dart changes keep that cheap: (1) a modified compiler that takes the previous compiled output as a second input and keeps the new output as similar as possible; (2) a new **linker** that decides per function what can reuse the code already in the IPA. Shorebird says typically ≥98% of patched code runs from the store binary at full CPU speed. Changed code, and code depending on it, runs in the interpreter.
- **Simulator:** the interpreter targets physical arm64 iOS only. iOS patches don't install on the simulator. Android emulators work.

**Patch format and flow.** `shorebird release` builds and uploads the release binary (private GCS bucket). `shorebird patch` downloads the matching release, builds a **binary diff** between release and new build, and uploads it to `cdn.shorebird.cloud`. On launch the updater (background thread) asks `api.shorebird.dev` with app ID, track, release version, platform, arch, client ID, current patch number. The response carries patch number, SHA-256 and URL. The device downloads, hash-checks, applies the diff to the release binary and reports events (download, first good launch, failures). A patch that fails to launch is marked bad locally (no crash loops). The patch number is exact; the internal diff/bytecode format is not documented publicly (**unverified** beyond "binary diff").

**Signing.** Managed RSA-3072 keys in Google Cloud KMS (2048-bit before 2026-12-03), or self-managed RSA 2048–8192 (PEM). `--sign-cmd` signs externally (stdin to base64 signature), with documented Vault, GCP/AWS/Azure KMS and 1Password examples. The public key is embedded at `shorebird release`. The device verifies the signature; on Flutter ≥3.47.7/3.47.8 it does so before download. `patch_verification: install_only | strict`. The hash check is explicitly *not* a security feature. Algorithm on device: RSA with SHA-256 PKCS#1 v1.5 per the KMS examples (exact on-device algorithm **unverified**).

**Performance.** Shorebird publishes no interpreter multiplier: "Interpreters are slow", "patched builds can sometimes run slower than release builds due to iOS restrictions", "there is currently no good way to predict if a patch will cause a performance change", "9 out of 10 patches do not run into unexpected non-local changes". The CLI warns below 90% link, refuses below 20% by default, and offers `--min-link-percentage`.

**What can't be patched:** native code (Java/Kotlin/ObjC/Swift), native resources (icons, splash), new font families/weights, the Flutter version, and new native plugins. Flutter `pubspec` assets can be patched on Flutter ≥3.50.2 (≤100 MB per patch).

**Release tracking.** Stable only. New quarterly minors are supported "within 5 business days", patch releases "within 1 business day". Only the newest release gets hotfixes. Supported list (2026-12-30): 3.50.4 (latest, Nov/Dec 2026; the page contradicts itself on the date), 3.47.9, 3.44.9, 3.41.9. Older lines are marked "Upgrade". Minimum release versions: Android/iOS 3.24.0. This is the bar any competitor would be measured against.

**Commercial.** Hosted only: "Self-hosting: Not available on any plan, including Enterprise". Pricing: Hobby $0 (5k patch installs/mo), Pro $20/mo (25k), Business $400/mo (500k), Enterprise custom (SSO, SCIM, audit logs/SIEM, protected tracks with patch approvals, freeze windows, Flutter LTS add-on). Overage $0.002/install. No partner, reseller or white-label-platform programme is mentioned. A public API exists, but its scope wasn't reviewed (**unverified**).

### 1.2 Upstream Dart "Dynamic Modules" (experimental, BSD)

From `dart-lang/sdk` `pkg/dynamic_modules` README and `pkg/dart2bytecode/docs/bytecode.md`:
- Delivers Dart libraries to an existing app at runtime. In AOT it uses **bytecode plus an interpreter embedded in the runtime**, which needs "a build-time flag when building Dart" (flag spelling varies: `DART_DYNAMIC_MODULES` / `--dart-dynamic-modules`, **unverified** which is current).
- "work-in-progress and experimental … we don't recommend taking a dependency on it for projects used in production today." "We don't ship this as part of the Dart or Flutter SDKs."
- **Additive only:** "Dynamic modules cannot replace an existing declaration in the application." The host must declare a "dynamic interface". By default nothing is exposed, not even `dart:core`.
- Loads only if the host and module used the same app code, dynamic interface and SDK tools version, which gives a natural runtime fingerprint.
- No sandbox: the module runs in the same context.
- Implication: a Flutter build would need an engine built with the flag (a build-config change; whether engine glue code is also needed is **unverified**). The interpreter is upstream BSD code we would not have to maintain alone. It cannot hot-fix an arbitrary function, only extend seams the app designed for.

### 1.3 dart_eval / flutter_eval (pure-Dart interpreter packages, BSD-3)

- `dart_eval` 1.0.2 (published ~mid-Dec 2026): "a fully Dart-based implementation of a bytecode compiler and runtime". The analyzer produces an AST, which compiles to typed register bytecode (`.evc`) run by a Dart interpreter. Performance is "roughly comparable to Python". Partial support for async, streams and isolates, plus edge-case semantics. Runtime overrides swap function/constructor implementations, versioned with semver so they retire after the next store release. Its FAQ says Apple's guidelines are "unclear".
- `flutter_eval` 1.0.1 (~Dec 2026): `HotSwapLoader` plus `HotSwap` widgets with IDs, and `@RuntimeOverride` functions compiled to `.evc`. Update strategies are immediate, cache and cacheApplyOnRestart (release default). A sandbox gates filesystem, network and MethodChannel permissions. It bridges a subset of Flutter widgets (some partial). Size was +0.4–1.4 MB (measured at v0.4.5). Single maintainer (ethanblake.xyz); bus-factor risk.
- Key property: **no engine or SDK fork.** It is a pub package in the app's AOT build, and it works on the simulator and emulator. The cost is that only code written against the bridged API, at pre-declared seams, can change.

### 1.4 Server-driven UI: `rfw` (Flutter team, BSD-3)

`rfw` 2.0.0 (flutter.dev): declarative remote widget libraries (`.rfwtxt` text, `.rfw` binary) over app-compiled local widget libraries, with events back to the app. "Cannot represent executable closures"; "doesn't let you create those widgets"; moving a whole app to it "won't work". PatchPilot already chose its own `ui-v1` over rfw (Track B). That decision still stands: rfw would only change the wire format.

### 1.5 Others

| System | Approach | Status (2026-12) |
|---|---|---|
| Fair (58.com/wuba) | Dart compiled to JSON DSL + JS logic | Open source; last adaptation noted Flutter 3.10 (Aug 2023), effectively stale (GitHub/search) |
| MXFlutter (Tencent) | JS-driven Flutter | Unmaintained per Chinese write-ups (secondary, **unverified**) |
| Tencent Conch / Shiply Flutter dynamic | Internal dynamic framework | Proprietary; mechanism **unverified** |
| MTFlutter (Meituan) | Internal | Not open-sourced (secondary, **unverified**) |
| `flutter_patcher` (community, 0.1.2) | Redirects Android library load to a downloaded full `libapp.so` | Android only; the author avoids iOS because of policy; that design hits the literal Play `.so` ban |
| OverPush | Hosted "Shorebird alternative" | Marketing only; mechanism **unverified** |

Flutter engine note: the engine source moved into `flutter/flutter` (`engine/` directory) in late 2024. It builds with depot_tools/`gclient` and the `et` engine tool (Flutter engine docs). Any fork is now a fork of the whole monorepo, rebased every quarter.

---

## 2. Store policy (current text, read 2026-12-30)

### Apple

**Apple Developer Program License Agreement §3.3.1(B) "Executable Code"** (live page; the Schedule 2 footer reads "LYL262 October 29, 2026"; the agreement's own revision date was not found on the page):

> "Except as set forth in the next paragraph, an Application may not download or install executable code. Interpreted code may be downloaded to an Application but only so long as such code: (a) does not change the primary purpose of the Application by providing features or functionality that are inconsistent with the intended and advertised purpose of the Application (b) does not bypass signing, sandbox, or other security features of the OS; and (c) for Applications distributed on the App Store, does not create a store or storefront for other Applications."

**App Review Guideline 2.5.2** (page "Last Updated: October 16, 2026"):

> "Apps should be self-contained in their bundles, and may not read or write data outside the designated container area, nor may they download, install, or execute code which introduces or changes features or functionality of the app, including other apps. Educational apps designed to teach, develop, or allow students to test executable code may, in limited circumstances, download code provided that such code is not used for other purposes. …"

**Guideline 4.7 / 4.7.2** covers HTML5/JS mini apps etc. ("may not extend or expose native platform APIs or technologies to the software without prior permission from Apple"). Not directly our case, but it shows Apple's stance on exposing native APIs to downloaded code.

**Verdict, iOS:** *Interpreted* Dart, limited to fixes and changes consistent with the advertised purpose, fits the DPLA text. Shipping new machine code is impossible: it is banned by 3.3.1(B), and iOS code signing also blocks it technically. Third-party App Store apps cannot JIT; Shorebird's design (interpreter on iOS only) reflects this, but we did not fetch Apple's entitlement docs this session, so the JIT restriction stays **unverified**. Guideline 2.5.2 literally forbids code that "introduces or changes features or functionality", which conflicts with the DPLA allowance. Apple enforces case by case. Precedent (React Native CodePush/Hermes, Shorebird) suggests interpreted bug-fix updates get through review, but that is an observation, not policy (**unverified**). Needs written counsel opinion (SP2/SP7).

### Google Play

**Device and Network Abuse** (support.google.com/googleplay/android-developer/answer/9888379):

> "An app distributed via Google Play may not modify, replace, or update itself using any method other than Google Play's update mechanism. Likewise, an app may not download executable code (such as dex, JAR, .so files) from a source other than Google Play. This restriction does not apply to code that runs in a virtual machine or an interpreter where either provides indirect access to Android APIs (such as JavaScript in a webview or browser)."

Violation examples include "Apps or third party code (for example, SDKs) that download executable code, such as dex files or native code".

**Is downloading a new `libapp.so` / AOT snapshot allowed?** A Dart AOT snapshot is ARM machine code in an ELF shared object. The text names ".so files" and "native code" outright. Shorebird's FAQ claims compliance because the code "runs in the Dart VM". That is a contestable reading: AOT code runs directly on the CPU with the Dart runtime as a library, not in an interpreter, and `dart:ffi` gives direct native access, which is not "indirect access to Android APIs". **Verdict, Android:** interpreted Dart bytecode with **no new FFI or platform-channel surface** fits the exception. Downloading AOT machine code is a policy risk PatchPilot should not take, even though Shorebird does. Our existing Track A design (interpret on Android too) is the right call. Needs written counsel opinion (SP3/SP7).

---

## 3. Feasibility for PatchPilot

### 3.1 What a Shorebird-class build requires

1. **Flutter monorepo fork** per supported stable (engine + tool + buildroot changes), CI that builds engine artifacts for android-arm64/arm/x64 and ios-arm64 (release + profile), and a host-artifact mirror (Shorebird serves via `download.shorebird.dev`).
2. **Dart SDK fork**: an AOT-compatible interpreter (or upstream dynamic-modules interpreter, extended to *replace* declarations, which upstream explicitly doesn't support), a "stable output" compiler mode, and a linker that maps unchanged functions to the release snapshot. This is the hard part Shorebird keeps private; we would write it from scratch.
3. **Patch generator CLI**: `patchpilot flutter release` (record base snapshot, engine rev, Dart SDK, plugin set, flavour) and `patchpilot flutter patch` (rebuild, link against base, emit bytecode for unlinked functions, refuse native/plugin/asset/font changes).
4. **On-device loader** in the engine, which only receives a path that our Kotlin/Swift layer already verified (ADR-0016 pattern): roots, content + deployment signatures, target, generation, hashes, then boot; quarantine after two unhealthy starts and fall back to the store build.
5. **Symbolication** for crashes inside interpreted frames.
6. **Server**: `apps.framework = flutter` allowed for runtimes/updates (narrow ADR-0030), format `flutter-dart-patch-v1` in the allowlist (ADR-0014 point 4), runtime fingerprint schema 2 (engine rev, Dart SDK, base snapshot hash, plugins, flavour; ADR-0012).

**Signing integration is the easy part.** Our model (customer-held P-256 content key, delegated or customer deployment key, DSSE, generations; ADR-0005/0014) is payload-agnostic, and verification stays in native code before the engine sees bytes. Nothing in Shorebird's RSA scheme is needed.

### 3.2 People, time, cost (estimates, not commitments)

| Item | Estimate |
|---|---|
| Skills | Dart VM internals (compiler, snapshot, runtime), Flutter engine C++/GN/gclient, iOS and Android native, Rust or C for the updater, fuzzing |
| Team | 2 senior engineers with Dart VM/engine experience plus the founder on server/CLI/console. The current team has neither skill (spike brief, "open founder decision") |
| A0 spike (interpreter replaces one function, both devices) | 6–10 weeks per the existing brief. Realistically 10–16 weeks if building interpreter + linker from scratch, because Shorebird's Dart pieces are private (**estimate**) |
| To beta parity with Shorebird's iOS linker | 12–24+ months, matching IMPLEMENTATION_PLAN §14 |
| Ongoing | Every Flutter stable (about 4 minors/yr plus frequent patch releases): rebase the monorepo fork and Dart fork, rebuild artifacts, rerun the physical-device matrix. Roughly 0.5–1 FTE permanently. Shorebird sets customer expectations at ≤5 business days for minors and ≤1 for patches |
| Infra | Engine builds are large and slow (exact disk and time **unverified**; measure in A0). Need macOS CI for iOS artifacts |

### 3.3 Risks

- **Upstream churn:** the engine monorepo move (late 2024), the archived Shorebird engine fork (Oct 2026) and Dart VM snapshot-format changes all land every quarter. Impeller-only rendering on iOS, plus the Dart compiler pipeline, `dart2bytecode` and dynamic-modules work, are moving targets (exact Impeller status in 3.50 **unverified**).
- **Interpreter cost:** Python-class speed for interpreted code (dart_eval FAQ). Without a linker, any patch that touches a hot path regresses visibly.
- **Policy:** Apple's case-by-case review; Play's literal `.so` ban if anyone is tempted to ship AOT on Android.
- **Security:** an interpreter parsing downloaded input is new attack surface (fuzzing, external review per ADR-0005). Dynamic modules have no sandbox.
- **Competition:** Shorebird is funded, focused, cheap at the low end ($0–$20/mo) and already supports four Flutter lines. A late, slower clone has weak differentiation unless trust (customer-held P-256 keys, two-key approvals) and cross-framework console are the selling point.
- **Licensing:** Flutter, Dart and the Shorebird engine fork are BSD-3. The Shorebird updater and CLI are MIT/Apache-2.0 (reusable with notices). The Shorebird Dart fork is private and not available. The `policy-and-licensing-review.md` inventory rows are still "to verify"; record these findings there when P11 starts (no edit made here).

---

## 4. Alternatives that avoid an engine fork

| Option | What customers get | Cost to us | Policy | Notes |
|---|---|---|---|---|
| **SDUI (`ui-v1`, Track B)** | Change screens, copy, layout and actions at runtime; no logic changes | Already planned: B1 6–8 wks, B2 3–4 wks | Data, not code: safest on both stores | Covers a large share of "hotfix a screen" needs; zero engine maintenance |
| **dart_eval/flutter_eval seams** | Replace functions/widgets the app wrapped in `HotSwap`/`@RuntimeOverride` ahead of time | Pub dependency + native verification + `.evc` format + CLI wrapper: ~2–4 months (**estimate**) | Interpreted bytecode; no new native surface if we disallow MethodChannel permissions in patches | Pure Dart, works on simulator/emulator, BSD. Python-class speed; partial Flutter bridge; single-maintainer dependency (we may need to fork the package, which is cheap compared with an engine fork) |
| **Upstream Dart Dynamic Modules** | Additive modules at declared interfaces | Custom engine *build flag* per Flutter version; experimental API churn | Interpreted bytecode | Not production-ready per its README. Watch item; could replace dart_eval later with Google-maintained code |
| **Integrate/partner with Shorebird** | Full Dart code push today | Low engineering; business negotiation | Shorebird's own stance (AOT on Android = grey) | No self-hosting; devices talk to Shorebird's API/CDN with Shorebird's RSA signing, so patches can't flow through our DSSE/two-key/generation model. Realistic forms: (a) docs telling Flutter customers to use Shorebird for Dart and PatchPilot for data/UI/flags; (b) console read-only status via Shorebird API if one exists (**unverified**); (c) a commercial partnership (founder call) |
| **"Flutter = data/config/UI documents only"** | P10 data SDK + Track B | None beyond plans | Safe | Honest positioning; consistent with ADR-0001 today |
| **Build fork (Track A as written)** | Shorebird-class code push under our trust model | 2 VM/engine engineers, 12–24+ months, permanent 0.5–1 FTE | iOS fine if interpreted; Android fine if interpreted | Highest cost and highest risk; only differentiator is the trust model |

---

## 5. Recommendation

### 5.1 Decision matrix

Scores 1 (poor) to 5 (good). Weights reflect a solo/small team with an RN MVP still in flight.

| Criterion (weight) | Build fork | Integrate/partner Shorebird | Interpreter package seams | SDUI-only |
|---|---|---|---|---|
| Customer capability (3) | 5 | 5 | 3 | 2 |
| Fits our trust model: customer keys, two-key, generations (3) | 5 | 1 | 5 | 5 |
| Store-policy safety (3) | 4 | 3 | 4 | 5 |
| Build cost / time to value (3) | 1 | 5 | 4 | 5 |
| Ongoing maintenance (3) | 1 | 5 | 4 | 5 |
| Skills we have today (2) | 1 | 5 | 4 | 5 |
| Differentiation vs Shorebird (2) | 3 | 1 | 3 | 2 |
| Performance (1) | 4 | 5 | 2 | 4 |
| **Weighted total (max 100)** | **55** | **75** | **79** | **87** |

Reading: SDUI-only plus interpreter seams together score best on risk and cost. Shorebird integration scores well on cost but fails our core security promise, so it suits a "coexist and refer" message, not a PatchPilot feature. Building the fork only wins if capability parity becomes the business goal *and* VM/engine engineers are funded.

### 5.2 Recommendation

1. **Flutter positioning now:** data/config (P10, built) + `ui-v1` screens (Track B). No "Flutter code push" claim anywhere.
2. **P11 changes from "fork the engine" to "seam-based Dart bytecode", time-boxed.** Prototype a `flutter-dart-evc-v1` content format: dart_eval `.evc` bytecode, signed with the existing content key, deployed with the deployment key, verified natively, loaded by a thin Dart plugin at declared seams. Evaluate Dart Dynamic Modules in parallel as the long-term base.
3. **Defer the full engine + Dart fork** (A0 spike as written) until a founder-approved hire with Dart VM experience exists. The trigger is measured demand: e.g. ≥N paying Flutter customers asking for arbitrary-function patches that seams can't cover (founder sets N).
4. **Never ship AOT/`.so` downloads on Android**, even though a competitor does.
5. **Tell Flutter prospects who need arbitrary Dart patching today to use Shorebird for code and PatchPilot for data/UI/flags.** Optional: approach Shorebird about partnership (founder).

### 5.3 Phased P11 plan with gates

**P11.0 Desk + licence (no devices, 1–2 weeks)**
- This report; record licences (Flutter/Dart BSD-3, Shorebird engine fork BSD-3, updater/CLI MIT/Apache-2.0, Dart fork private, dart_eval/flutter_eval/rfw BSD-3) in `policy-and-licensing-review.md`; fill SP2/SP3 with the quotes in §2.
- Commission written policy opinions (Apple 3.3.1(B) + 2.5.2; Play exception) for "interpreted Dart bytecode at declared seams, no new native/FFI/channel surface".
- **Gate G0:** founder picks the path (§6).

**P11.1 Lab without physical devices (4–6 weeks, separate repo, never merged into patchpilot-BE)**
- Sample Flutter app pinned to one stable (3.50.x, or match FVM if a project pins one) with 3–5 `HotSwap`/override seams (price formatting, validation rule, feature screen).
- CLI prototype: compile `.evc`, build manifest, sign through existing `internal/signing` with test keys; draft server allowlist entry `flutter-dart-evc-v1` (spec only).
- Native verification reused from the Kotlin/Swift data SDKs; Dart loads only verified bytes.
- Run on the Android emulator (arm64 on Apple silicon) and the iOS simulator: dart_eval is pure Dart, so unlike Shorebird it runs there.
- Host benchmarks: interpreted vs compiled for each seam; parser fuzzing of `.evc` loading (cargo-fuzz style, or Dart fuzz harness).
- Dynamic Modules: build Dart SDK with the flag, run upstream `pkg/dynamic_modules` tests on macOS host; try building a Flutter engine with the flag (record disk, time, any glue needed).
- **Gate G1:** seams work end to end on emulator/simulator with signed bundles; the benchmark is within the budget the founder sets beforehand; a fuzz run is clean; the API restrictions (no MethodChannel/FFI/file/network permissions in patches) are enforceable in the CLI.

**P11.2 Physical devices (3–4 weeks; needs one arm64 iPhone with an Apple Developer account, plus one current and one low-end arm64 Android phone)**
- Release builds; cold start median of 20 runs with and without a patch; frame times on a patched hot path; binary size delta; corrupt and expired patch fallback; crash-loop quarantine after two starts; offline behaviour.
- **Gate G2:** device numbers within budget; fallback proven; written policy opinions received and favourable.

**P11.3 Security and store trial (4–8 weeks)**
- Threat model for the interpreter input path; external review (ADR-0005 rule).
- TestFlight build plus a Play internal-testing build of the sample app; then one real App Store and one Play production submission of the sample (no customer apps).
- **Gate G3:** review findings closed; both stores accept; ADR drafted (format, fingerprint, CLI, server changes). Only then does the console expose "Flutter function updates (seam-based)", worded precisely, not "code push".

**P11.4 (optional, conditional) Engine/Dart fork spike**: the existing A0 brief, started only after a VM/engine hire and a demand trigger. Add a rebase-effort measurement on two consecutive stables, and an Android interpreter (not AOT) requirement.

---

## 6. Founder decisions needed

1. **Path:** approve reframing P11 to seam-based interpreter bytecode (dart_eval now, Dynamic Modules watch), deferring the engine fork. Or keep the fork plan and fund the hire.
2. **Hire/contract:** whether to budget a Dart VM/engine engineer at all in the next 12 months.
3. **Performance and size budgets** for G1/G2 (cold-start delta, interpreted slowdown on a seam, binary growth), set before measuring.
4. **Policy counsel:** commission the written Apple and Play opinions (SP2, SP3, SP7).
5. **Shorebird stance:** "coexist and refer" in docs, approach for a partnership, or stay silent.
6. **Dependency risk:** accept depending on a single-maintainer package (dart_eval/flutter_eval), with a plan to fork it if abandoned.
7. **Devices and accounts:** buy or obtain a low-end Android phone; activate Apple Developer Program for release builds (compatibility matrix shows none online today).
8. **Marketing line:** confirm that Flutter stays "data and UI updates" on the site until G3 passes.

---

## Sources

Shorebird
- System architecture: https://docs.shorebird.dev/code-push/system-architecture/
- FAQ (store policy, simulator, version support, what can't be patched, no self-hosting): https://docs.shorebird.dev/code-push/faq/
- Patch performance / link percentage: https://docs.shorebird.dev/code-push/performance/
- Flutter version support: https://docs.shorebird.dev/getting-started/flutter-version/
- Patch signing: https://docs.shorebird.dev/code-push/guides/patch-signing/
- Pricing: https://shorebird.dev/pricing
- Engine fork (BSD-3, archived 2026-10-23): https://github.com/shorebirdtech/engine
- Flutter monorepo fork (BSD-3): https://github.com/shorebirdtech/flutter
- Updater (MIT/Apache-2.0): https://github.com/shorebirdtech/updater
- CLI repo (MIT/Apache-2.0): https://github.com/shorebirdtech/shorebird
- Notes on code push (mirror): https://www.github.com/jonsamp/shorebird/blob/main/NOTES_ON_CODEPUSH.md

Dart / Flutter
- Dart Dynamic Modules README: https://dart.googlesource.com/sdk/+/refs/heads/dev/pkg/dynamic_modules/
- Dart bytecode format: https://dart.googlesource.com/sdk/+/stable/pkg/dart2bytecode/docs/bytecode.md
- Flutter engine dev environment (monorepo): https://flutter.googlesource.com/mirrors/flutter/+show/HEAD/docs/engine/contributing/Setting-up-the-Engine-development-environment.md
- rfw: https://pub.dev/packages/rfw
- dart_eval: https://pub.dev/packages/dart_eval
- flutter_eval: https://pub.dev/packages/flutter_eval

Store policy
- Apple App Review Guidelines (2.5.2, 4.7; Last Updated October 16, 2026): https://developer.apple.com/app-store/review/guidelines/
- Apple Developer Program License Agreement (§3.3.1(B)): https://developer.apple.com/support/terms/apple-developer-program-license-agreement/
- Google Play Device and Network Abuse: https://support.google.com/googleplay/android-developer/answer/9888379?hl=en

Other approaches (secondary unless noted)
- Fair (wuba): https://github.com/wuba/Fair
- Flutter dynamic research (Chinese, MXFlutter/MTFlutter status): https://juejin.cn/post/7174978087879671865
- Tencent Shiply Flutter dynamic: https://shiply.tds.qq.com/document/en-US/flutter-dynamic/overview/
- flutter_patcher write-up: https://dev.to/_55d75133ad4e878cdf076/why-i-built-an-open-source-alternative-to-shorebird-for-flutter-android-dol
- Shorebird alternatives topic: https://github.com/topics/shorebird-alternative
