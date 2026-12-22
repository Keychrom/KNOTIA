# KNP — Server Authentication

- Spec: `federation/authentication`
- Version: 0.1 (draft, not yet implemented)

## 1. Goals

- Verify that an incoming KNP request was sent by the instance it claims to be.
- Protect request integrity (method, path, host, body digest, date).
- Require no shared secrets between instances.

## 2. Instance Keys

- Each instance holds an Ed25519 key pair.
- The public key is published in the discovery document (`.well-known/knotia`) and at its `keyId` URL.
- Private keys are stored outside the repository (environment / secret mount / OS keystore) and must never be committed.

## 3. Signed Requests

KNP uses an HTTP Signature profile (draft-cavage compatible shape):

```
Signature: keyId="https://instance-a.example/knp/v1/keys/main",
           algorithm="ed25519",
           headers="(request-target) host date digest",
           signature="base64…"
```

Required signed headers:

| Header | Notes |
| --- | --- |
| `(request-target)` | method + path |
| `host` | target host |
| `date` | RFC 1123; reject if skewed more than 5 minutes |
| `digest` | e.g. `SHA-256=base64…` for requests with a body |
| `content-type` | for POST requests |

## 4. Verification Steps

1. Parse `Signature` and extract `keyId`.
2. Fetch and cache the remote instance's public key (bounded TTL).
3. Rebuild the signing string from the listed headers.
4. Verify the Ed25519 signature.
5. Verify `date` freshness and `digest` against the raw body.
6. Reject with `401` on failure, `400` on malformed input.

## 5. Key Rotation

- Discovery may publish multiple keys. `keyId` is stable for the lifetime of a key.
- Rotated-out keys remain verifiable for a grace period (recommended: 7 days).

## 6. Future Work

- Align with RFC 9421 (HTTP Message Signatures) once ecosystem support is settled.
- Optional instance-level reputation and block lists.
