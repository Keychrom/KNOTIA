# KNOTIA Core — Identity

- Spec: `core/identity`
- Version: 0.1 (draft)

## 1. Identity Model

KNOTIA distinguishes three concepts:

1. **Internal ID** — opaque UUID (or URN derived from it) used inside a KNOTIA instance.
2. **Handle** — human-readable, domain-scoped address: `@username@server.example`.
3. **Public identity** — a public-key-based identifier used for signatures and ownership proofs.

An external account (ActivityPub actor, Nostr public key, AT Protocol DID) is **not an alias** of a KNOTIA account. It is an independent identity that may be **linked** to a KNOTIA account through proof of ownership.

## 2. Identifiers

| Form | Example | Protocol |
| --- | --- | --- |
| KNOTIA URN | `urn:knotia:user:9f1c…` | `knotia` |
| KNOTIA handle | `@suiren@social.example` | `knotia` (local domain) |
| ActivityPub acct / URL | `@alice@mastodon.social`, `https://…/users/alice` | `activitypub` |
| Nostr public key | `npub1…` | `nostr` |
| AT Protocol DID | `did:plc:…`, `did:web:…` | `atproto` |

Explicit protocol prefixes are accepted to remove ambiguity: `nostr:npub1…`, `atproto:suiren.bsky.social`, `activitypub:@user@host`.

### 2.1 Handles

- Handles are case-insensitive for the username and domain parts when compared.
- Local handles are rendered as `@username@<instance-domain>`.
- Long-term goal: domain-based handles combined with public-key identities so users can retain their identifier across server moves.

## 3. Public Identity Keys

- Default key type: Ed25519.
- Encoding: base64 (wire) / multibase where protocol-specific formats require it (e.g. Nostr bech32 `npub`).
- The server must not require custody of user private keys. Client-side signing and external signers are preferred.

## 4. Ownership Proofs

Linking an external identity requires proof that the user controls it.

| Protocol | Proof method (identifier) | Description |
| --- | --- | --- |
| ActivityPub | `http-get` | Fetch the actor document from the claimed identity; it must contain the server-issued/validated challenge (16+ characters, e.g. in `summary` or an attachment). |
| Nostr | `nostr-signature` | Sign a server-issued challenge with the account's secret key; verify with the `npub` public key (Schnorr secp256k1). |
| AT Protocol | `atproto-did` | Verify DID control and handle resolution (bi-directional handle ↔ DID check). |

A linked identity is `verified` only after a proof verifier succeeds. Unverified requests must not be presented as linked identities.

## 5. Resolution

The Identity Resolver parses an identifier into `{protocol, identifier, instance, handle}` and resolves remote profiles through the matching adapter. Resolution failures must not create partial identity records.
