# Signing keys: setup, rotation and recovery

For customers and for PatchPilot support. Applies ADR-0005 and ADR-0014; formats are in `docs/spec/update-protocol-v1.md`. Not yet tested on devices (P6), and not yet reviewed externally.

PatchPilot never holds a customer's root or content private key. The API accepts public keys and signatures only. A device trusts the root embedded in its store binary, and from there only roots that chain to it.

## Keys and where to keep them

| Role | Signs | Keep it |
|---|---|---|
| root | new root versions (key lists and roles) | offline: a hardware token or an encrypted file on a machine that isn't on the network. Use two root keys with threshold 2 in production, stored apart. |
| content | update manifests | in CI's secret store or a KMS; one per pipeline is fine |
| deployment | deployment metadata (P5) | with whoever approves rollouts, or a scoped service key (P5) |

`patchpilot keys generate --out <file>` writes a PKCS#8 private key with mode 0600 and the public key to `<file>.pub`. The CLI refuses to sign with a key file other users can read.

## First root

1. Generate the keys: `patchpilot keys generate --out root-1.pem`, and the same for `root-2.pem`, `content.pem` and `deploy.pem`.
2. Build the root: `patchpilot root create --version 1 --root-key root-1.pem.pub --root-key root-2.pem.pub --root-threshold 2 --content-key content.pem.pub --deployment-key deploy.pem.pub --channel production --out root.json`.
3. Sign it with each root key, on the offline machine: `patchpilot sign --type root --key root-1.pem --in root.json --out root.env.json`, then `patchpilot sign --type root --key root-2.pem --in root.env.json --out root.env.json`.
4. Upload it with a `roots:write` token: `patchpilot root push root.env.json`.
5. Embed `root.env.json` in the app before building the store binary (the SDK reads it in P6).

The first upload is trust on first use on the server. If someone else uploads a version 1 first, delete nothing: devices only trust the embedded root, so their content will be refused. Resetting an app's root chain needs an offline staff procedure that doesn't exist yet (planned with the staff tools in P9); until then, register a new app.

## Rotating a content or deployment key

Do this on a schedule (yearly) and at once if a key may have leaked.

1. Generate the new key.
2. `patchpilot root pull --out current.json` to see the current version N.
3. `patchpilot root create --version N+1` listing the same root keys and the new content (or deployment) key.
4. Sign with a threshold of the current root keys. Because the root keys didn't change, that also satisfies the new root's threshold.
5. `patchpilot root push`. From then on the server only accepts signatures from the new key. Updates already signed stay valid for devices that have them.
6. Replace the key in CI and destroy the old private key.

Devices learn of root N+1 when they next check for updates (P5/P6), so an old content key can still sign content those devices accept until then. After a suspected leak, push the new root first, then publish nothing signed by the old key.

## Rotating root keys

1. Generate the new root key(s).
2. Build root N+1 listing the new root keys.
3. Sign with a threshold of the *old* root keys and a threshold of the *new* ones. Both are required.
4. Push, then retire the old root keys. Keep them until every supported store binary embeds a root at or after N+1.

## Expiry

A root has an expiry date (default one year). After it passes, the server refuses new signatures until a newer root is uploaded, and devices refuse new content. Content they already run keeps running. Put a calendar reminder a month before `expiresAt` and rotate.

## Losing or leaking keys

| What happened | Effect | What to do |
|---|---|---|
| Content key lost | can't sign new updates | rotate the content key (above) |
| Content key leaked | an attacker who can also reach your app's delivery path could ship content your devices accept | rotate at once; check the audit log for `update.sign` events you didn't make |
| Fewer than threshold root keys lost | still able to rotate | rotate root keys now, while you still can |
| Threshold of root keys lost | no new root can ever be signed for that chain | ship a store release with a new embedded root (new chain). Devices on old binaries keep their current content but accept nothing new once the content key or root expires. |
| Root keys leaked | an attacker can rotate your keys away | rotate root keys immediately; if the attacker rotated first, ship a store release with a new embedded root |

## Support checklist

- Never ask a customer for a private key, and never accept one. The API refuses request bodies that contain a PEM private key.
- Every root upload and signature, accepted or refused, is in the organization's audit log (`root.upload`, `update.sign`).
