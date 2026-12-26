# Cryptography inventory

ASVS 5.0 V11.1.1 to V11.2.3. Every key and secret PatchPilot or its customers hold, the algorithm, where it lives and how it is replaced. Key management follows NIST SP 800-57 Part 1 in spirit: each key has one purpose, a named holder and a replacement procedure. All primitives come from the Go standard library (`crypto/*`), the platform crypto of each SDK, or the provider's own SDK. There is no custom algorithm.

## Update and data signing (customer held)

| Key | Algorithm | Holder and location | Rotation |
|---|---|---|---|
| Root keys | ECDSA P-256, SHA-256 | Customer, offline; two keys with threshold 2 recommended in production | New root version signed by the old threshold (`docs/ops/key-rotation.md`) |
| Content key | ECDSA P-256 | Customer CI secret store or KMS | Root-signed key list (`docs/ops/key-rotation.md`) |
| Deployment key | ECDSA P-256 | Customer approver, or a scoped delegated key (ADR-0015, threat T13) | Root-signed key list |
| Data signing key | ECDSA P-256 | Customer (ADR-0027) | Root-signed key list |

Devices verify these signatures with the SDK's platform crypto against the root embedded at build time (ADR-0014). Cross-language vectors: `make vectors`.

## Server secrets

| Secret | Algorithm | Location | Rotation |
|---|---|---|---|
| `STORE_CREDENTIAL_KEY` | AES-256-GCM, key derived with HKDF-SHA256 per label, random 96-bit nonce, row ID as associated data | Operator env file (customer-api, worker) | `docs/ops/key-rotation.md`, "Sealing keys" |
| `WEBHOOK_SECRET_KEY` | Same as above, own label | Operator env file (customer-api, worker) | Same |
| `IDP_TOKEN_KEY` | Same as above, own label; seals each customer session's IdP refresh token (ADR-0003 3d) | Operator env file (customer-api) | Change it: stored tokens stop opening and people sign in again before their next profile edit |
| Session tokens | 256-bit random (`crypto/rand`), stored as SHA-256 | Browser cookie; hash in `auth.sessions` / `staff.sessions` | Per sign-in; revocable singly, per identity, or by back-channel logout |
| Login flow state, nonce | 256-bit random; state stored as SHA-256; PKCE S256 verifier | Database for at most 10 minutes; state also in a host-only cookie | Per sign-in |
| API tokens (`ppat_`) | 256-bit random, stored as SHA-256 | Customer CI; hash in `api_tokens` | Customer revokes and creates a new one |
| Invitation codes | Random, stored as hash | Email to the invitee | Single use, expiring |
| Webhook endpoint secrets | 256-bit random; deliveries signed HMAC-SHA256 over `t.body` | Customer receiver; sealed copy in `webhook_endpoints` | Customer rotates in the console |
| Paddle webhook secret | HMAC-SHA256 (Paddle's scheme), 5-minute timestamp window | Operator env file | In Paddle, then the env file |
| Database role passwords, Valkey password, S3 keys | Provider schemes | Operator env file | `docs/ops/runbook.md`, "Rotating secrets" |

## Third-party credentials customers give us

| Credential | Algorithm | Notes |
|---|---|---|
| Google Play service account key | RSA-2048 (RS256 JWT) | Google issues RSA-2048 only (about 112-bit security). Accepted exception to the 128-bit preference in V11.2.3; it is sealed at rest and only accepted with `type: service_account` |
| App Store Connect API key | ECDSA P-256 (ES256 JWT, 20-minute tokens) | Sealed at rest |

## Transport

| Link | Protocol |
|---|---|
| Internet to edge | TLS 1.2 and 1.3 only (Caddy `protocols tls1.2 tls1.3`), certificates from ACME, HSTS two years |
| Services to Postgres, Valkey, S3 outside development | TLS required by config (`sslmode=verify-full`, `rediss://`, https) |
| Edge to apps on the host | Plain HTTP on a private bridge network (accepted, `docs/security/deploy-single-unit.md`) |
| Outbound (IdP, Paddle, stores, webhooks) | HTTPS through the egress proxy with normal certificate verification |

## Identity tokens

ID tokens and back-channel logout tokens are verified with go-oidc against the IdP's JWKS. Only RS256, PS256 and ES256 are accepted, whatever the IdP advertises (`internal/domain/identity/oidc.go`).

## Release signing

The Maven Central bundle is signed with the founder's PGP key `50D58FBD` (`docs/sdk/publishing.md`).
