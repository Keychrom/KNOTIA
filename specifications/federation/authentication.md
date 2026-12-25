# KNP — Server Authentication

- Spec: `federation/authentication`
- Version: 0.1
- Status: implemented in KNOTIA v0.1 (`server/knp/signature.go`, `keys.go`)

## 1. Goals

- Verify that an incoming KNP request was sent by the instance it claims to be.
- Protect request integrity (method, path, host, body digest, date).
- Verify the integrity of the activity envelope independent of transport.
- Require no shared secrets between instances.

## 2. Instance Keys

- Each instance holds an Ed25519 key pair.
- The public key is published in the discovery document (`.well-known/knotia`) and at its `keyId` URL (`/knp/v1/keys/main`).
- Private keys are stored outside the repository (default work-dir path `var/knp-key.json`, mode 0600, configurable with `KNOTIA_KNP_KEY_FILE`) and must never be committed.
- The key document served at `keyId` has the form:

```json
{
  "keyId": "https://instance-a.example/knp/v1/keys/main",
  "algorithm": "ed25519",
  "publicKey": "base64(raw 32-byte ed25519 public key)"
}
```

## 3. Signed HTTP Requests

KNP uses an HTTP Signature profile (draft-cavage compatible shape):

```
Signature: keyId="https://instance-a.example/knp/v1/keys/main",
           algorithm="ed25519",
           headers="(request-target) host date digest content-type",
           signature="base64…"
```

Required signed headers:

| Header | Notes |
| --- | --- |
| `(request-target)` | `method + " " + path?query` (lowercase method) |
| `host` | target host (including port when present) |
| `date` | RFC 1123 (HTTP date); reject if skewed more than 5 minutes |
| `digest` | `SHA-256=base64…` for requests with a body |
| `content-type` | for POST requests |

The signing string joins `header: value` lines with `\n` in the order listed by the `headers` parameter. `host` is the HTTP Host header (or the URL host when building the request). Multiple values of a header are joined with `", "`.

## 4. Verification Steps

1. Parse `Signature` and extract `keyId`.
2. Resolve the instance's public key: fetch the key document at `keyId` (cached, 1 hour TTL).
3. Rebuild the signing string from the listed headers.
4. Verify the Ed25519 signature.
5. Verify `date` freshness (max skew 5 minutes) and `digest` against the raw body.
6. Reject with `401` on failure, `400` on malformed input.

## 5. Embedded Activity Signature

In addition to the transport signature, every activity envelope carries a `signature` object:

```json
{
  "keyId": "https://instance-a.example/knp/v1/keys/main",
  "algorithm": "ed25519",
  "value": "base64…"
}
```

`value` is the Ed25519 signature over the JSON encoding of the activity with the `signature` field removed. Receivers verify it with the sender's public key in addition to the HTTP Signature. This protects fields (such as `emoji` and `emoji_url`) even if an intermediate forwards the activity body.

## 6. Key Rotation (implemented in v0.10)

- `keyId` remains stable across rotations (`/knp/v1/keys/main`). The active key signs all outbound requests and activities.
- An admin rotates the instance key with `POST /api/v1/admin/knp/rotate-key` (optional `grace_seconds`, default 7 days, range 60 s–90 days). The key file stores the new active private key plus retired public keys with `validUntil` timestamps.
- The key document at `keyId` publishes the active key and unexpired previous keys:

```json
{
  "keyId": "https://instance-a.example/knp/v1/keys/main",
  "algorithm": "ed25519",
  "publicKey": "base64(new active public key)",
  "previousKeys": [
    { "publicKey": "base64(retired public key)", "validUntil": "2026-12-29T12:00:00Z" }
  ]
}
```

- Verifiers resolve the key document and try the active key followed by unexpired `previousKeys` for both HTTP Signatures and embedded activity signatures. Cached key documents are refreshed once when signature verification fails, so a remote instance that cached the old key recovers immediately after a rotation.
- After `validUntil`, retired keys are no longer published and signatures made with them fail verification. Rotating again keeps unexpired older keys (up to their expiry).

## 7. Future Work

- Align with RFC 9421 (HTTP Message Signatures) once ecosystem support is settled.
- Optional instance-level reputation and block lists.
