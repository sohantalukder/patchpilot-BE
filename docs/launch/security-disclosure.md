# Vulnerability disclosure policy

Last checked: 2026-12-28. The public page is `/docs/security` on the public site (patchpilot-FE `src/web/app/docs/security/page.tsx`), and `/.well-known/security.txt` points at it. Keep the two in step with this file.

The safe harbour section is a draft for legal review. Not legal advice.

The reporting address is a placeholder: `security@<domain>`. The domain is not chosen (founder item). The site serves `security.txt` only when `SECURITY_CONTACT` and `PUBLIC_SITE_ORIGIN` are set, so no made-up address ships.

## Policy text

### Reporting a vulnerability

If you think you have found a security problem in PatchPilot, tell us. Email security@<domain> with:

- what the problem is and where (host, endpoint, SDK and version);
- steps to reproduce it, or a proof of concept;
- what an attacker could do with it;
- whether you have told anyone else.

Please do not put customer data, keys or tokens in the report. If you came across any, say so and delete your copy.

There is no encryption key for reports yet. If the report is sensitive, send a first message without the details and we will agree on a way to share them.

### In scope

- `www.<domain>`: the public site.
- `app.<domain>`: the customer console.
- `api.<domain>`: the customer API used by the console and the CLI.
- `updates.<domain>` and `events.<domain>`: the delivery and telemetry API that apps call.
- The SDKs: React Native, React Native data, Kotlin and KMP, Swift, Flutter, and the `patchpilot` CLI.

Problems we most want to hear about: a device accepting an update or data revision that its owner did not sign; one organization reading or changing another's data; approving your own deployment or store action; sign-in, session or two-factor bypass; reaching the staff service from the internet; server-side request forgery through webhooks or store calls.

### Out of scope

- The staff console and any host not listed above.
- Volumetric denial of service, load testing and spam.
- Social engineering, phishing and physical attacks.
- Services we use but do not run: the identity provider, Paddle, Resend, Google Play, App Store Connect, object storage and the host. Report their own flaws to them. Tell us if PatchPilot uses them in an unsafe way.
- Reports from automated scanners with no shown impact, missing headers with no exploit, clickjacking on pages with no actions, self-XSS, and SPF, DKIM or DMARC settings alone.
- Flaws that need a rooted or jailbroken device, or a compromised developer machine, unless they break update signing.
- Vulnerabilities in a customer's own app.

### Rules

- Use only accounts and organizations you created. Do not access, change or delete data that is not yours.
- Stop as soon as you have shown the problem. Do not keep access, move into other systems or use the problem further.
- Do not run tests that could degrade the service for others.
- Give us a reasonable time to fix the problem before you publish anything.

### What we aim to do

These are goals, not a service level agreement. PatchPilot is run by one person for now.

| Step | Goal |
|---|---|
| Confirm we received the report | 3 working days |
| First assessment and severity | 10 working days |
| Fix or mitigate | Critical within 2 days, high within 7, medium within 30, low in the next planned release, counted from when we confirm the problem |

The fix times follow our dependency policy in `docs/security/policy-and-licensing-review.md`. We will tell you when the problem is fixed and, if you agree, credit you by name.

### Rewards

There is no bug bounty and no paid reward.

### Safe harbour (draft for legal review)

If you act in good faith and follow this policy, we will not take legal action against you for your research, and we will not ask anyone else to. If someone else brings a claim over research that followed this policy, we will say that it was authorised. This covers only PatchPilot's own systems; we cannot authorise testing of the third-party services listed as out of scope.

## Before publishing

- Founder: choose the domain and create the `security@` mailbox, then set `SECURITY_CONTACT` and `PUBLIC_SITE_ORIGIN` for the public-web service (`infra/deploy/compose.yaml` does not pass them yet).
- Legal review of the safe harbour section.
- Decide whether to publish a PGP key for reports. If one is made, add an `Encryption` line to `security.txt`.
- Re-check the in-scope host list against `docs/ops/ingress-map.md` and `docs/security/pentest-scope.md`.
- `security.txt` expires on 2027-12-27 (`src/web/app/.well-known/security.txt/route.ts` in patchpilot-FE). Review the file and move the date before then.
