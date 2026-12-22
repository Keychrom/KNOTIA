# KNOTIA Architecture

> Status: v0.1 foundation. This document describes the target architecture and the subset currently implemented.

## 1. Overview

KNOTIA is a **modular monolith** written in Go, with a TypeScript/SvelteKit web client. The architecture separates three layers:

1. **KNOTIA Core** — native social network: identity, social graph, posts, interactions, notifications, media, moderation.
2. **Federation Protocol (KNP)** — KNOTIA's own instance-to-instance protocol.
3. **Protocol Adapters** — bridges to external protocols, behind a common contract and an interoperability layer.

```
Clients (Web / Desktop / Mobile / Third-party Clients)
        │
        ▼
KNOTIA API — REST + WebSocket (WebSocket planned)
        │
        ▼
KNOTIA Core
  Identity Service · Social Graph · Post Service · Interaction Service
  Notification Service · Media Service · Moderation Service · Federation Manager
        │
        ▼  (KNP: instance-to-instance)
Interoperability Layer
  Identity Resolver · Object Mapper · Activity Router · Capability Manager · Delivery Queue
        │
        ├── ActivityPub Adapter
        ├── Nostr Adapter
        └── AT Protocol Adapter
```

The core never depends on an external protocol. External protocols are reachable only through adapters.

## 2. Technology Choices

| Area | Choice |
| --- | --- |
| Backend | Go |
| Frontend | TypeScript + SvelteKit |
| Database | PostgreSQL (v0.1 uses an in-memory store behind a store package) |
| Cache / Queue | Redis or NATS |
| Search | PostgreSQL FTS / OpenSearch |
| API | REST + WebSocket |
| Media | S3-compatible storage |
| Deployment | Docker / OCI |

**Why Go:** strong concurrency, good fit for network services, single-binary distribution, easy self-hosting on Linux. The project starts as a modular monolith; federation, media and adapters can be split out later if needed.

## 3. Repository Structure

```
knotia/
├── docs/                        project documents
├── specifications/              core, federation (KNP), interoperability
├── server/                      Go module packages
│   ├── cmd/knotia/              entrypoint
│   ├── model/                   domain model (protocol-agnostic)
│   ├── store/                   persistence (in-memory for v0.1)
│   ├── adapter/                 adapter contract, registry, capability types
│   ├── interop/                 compatibility + interop layer
│   ├── knp/                     KNOTIA Network Protocol (KNP) v0.1
│   ├── apub/                    ActivityPub federation (WebFinger, actors, inbox, delivery)
│   ├── api/                     HTTP API
│   └── demo/                    simulated demo data
├── adapters/                    protocol adapters (separate Go packages)
│   ├── activitypub/
│   ├── nostr/
│   └── atproto/
├── web/                         SvelteKit client
├── sdk/                         TypeScript SDK
└── scripts/                     development helpers
```

A single Go module at the repository root lets `adapters/` import the shared contract in `server/adapter` and the domain model in `server/model` without publishing separate modules.

## 4. Domain Model

All objects are protocol-agnostic. Protocol-specific origin is preserved in `Source`.

### 4.1 Identity

- **Account** — native KNOTIA account: `id` (`urn:knotia:user:…`), `username`, `handle` (`@user@domain`), profile fields, optional public identity key.
- **LinkedIdentity** — a verified association between a KNOTIA account and an external identity:
  - `protocol`, `identifier` (e.g. `@user@mastodon.social`, `npub1…`, `did:plc:…`),
  - `proof` (verification method, challenge, signature) and `verified_at`.
- A linked identity is **not** an alias of the KNOTIA account. It is an independent identity related through proof of ownership.

### 4.2 Posts

A post carries:

- `id` (canonical KNOTIA URN), `author`, `content`, `visibility`, timestamps,
- `in_reply_to`, `quoted_post_id`, `attachments`, `tags`, `mentions`,
- `source`:
  - `protocol`, `canonical_object_id`, `source_object_id`, `source_author_id`,
  - `source_instance`, `original_timestamp`, `received_timestamp`, `signature_reference`.

The raw original payload is kept internally (not exposed by the API) so that external posts are never rewritten as if they were native. `Source.Protocol == "knotia"` marks a native object.

### 4.3 Visibility

Ordered from broadest to narrowest:

```
public < unlisted < followers < mentioned < private
```

**Privacy rule:** an operation may only target a visibility that is *at least as narrow* as the source visibility. If the target protocol does not list that visibility in its capabilities, the operation is refused with a privacy error — never widened.

### 4.4 Interactions

- **Reaction** — unified record for `like`, `emoji` and `repost`.
  - `original_kind` keeps the source-format kind.
  - `lossy` is set when conversion lost information (e.g. emoji reaction sent as a plain Like because the target only supports Like).
  - `delegated` marks reactions delivered to an external network.
- **Follow** — directed edge between actors, with the protocol over which it was established.
- **Notification** — unified per-account inbox (follow, reply, like, reaction, repost, mention).
- **Delivery** — audit record of every outbound adapter operation (status: delivered, partial, failed, refused).

## 5. Interoperability Layer

Implemented in `server/interop`:

| Component | Responsibility |
| --- | --- |
| **Identity Resolver** | Parses identifiers (`@user@host`, `urn:knotia:…`, `npub1…`, `did:…`, URLs) into protocol + identifier + instance; fetches remote profiles via adapters. |
| **Object Mapper** | Converts remote objects to the common model; preserves canonical/source identifiers, timestamps, signature reference and raw payload; builds external refs for outbound operations. |
| **Activity Router** | Routes user operations (post, reply, like, react, repost, follow) to local storage or the right adapter, enforcing capability and privacy checks, recording deliveries. |
| **Capability Manager** | Answers "can this protocol/server do X at visibility V?" from adapter capability declarations. Treats undeclared capabilities as unsupported. |
| **Delivery Queue** | Planned (v0.2). v0.1 records deliveries synchronously. |

### Capability Model

Each adapter reports a `CapabilitySet`:

- `supports`: map of capability → `full` | `partial` | `unsupported`,
- `visibilities`: the visibilities the protocol can faithfully represent,
- `notes`: human-readable limitations shown in the UI/API.

Capabilities include: `fetch_profile`, `fetch_post`, `publish`, `reply`, `follow`, `like`, `emoji_reaction`, `repost`, `quote`, `edit`, `delete`, `search`, `poll`.

Capabilities are **declared per adapter**, not guaranteed per server. A future Capability Registry will cache server-level observations (e.g. a Mastodon instance without EmojiReact support).

## 6. Adapters

Adapters live under `adapters/` and implement `server/adapter.Adapter`.

### ActivityPub (priority 1)

- Target: Mastodon, Pleroma, Misskey, and other fediverse servers.
- Adapter (`adapters/activitypub`): identifier resolution, WebFinger discovery, actor/note fetch (read).
- Native federation (`server/apub`, v0.3): every KNOTIA account is an ActivityPub Actor.
  - `GET /.well-known/webfinger?resource=acct:user@domain` → actor link
  - `GET /users/{username}` → Person document with per-account RSA public key (`#main-key`)
  - `POST /users/{username}/inbox` → signed inbound activities (HTTP Signature `rsa-sha256`, 5-minute Date skew, SHA-256 Digest)
  - `GET /users/{username}/outbox|followers|following`, `GET /ap/objects/{id}` (public/unlisted only)
  - Inbound: Create/Update/Delete Note, Follow (auto-Accept), Undo, Like, Announce, EmojiReact, Accept/Reject → unified posts, follows, reactions and notifications
  - Outbound: Create/Delete of local posts to remote ActivityPub followers (visibility-aware addressing) and Accept responses, recorded in the delivery log with one retry
  - Non-representable visibilities (`mentioned`, `private`) are refused, never widened
  - Outbound interactions: Follow (WebFinger + signed Follow), Reply (Create with `inReplyTo`), Like, EmojiReact, Repost to remote actors via their preferred (shared) inbox, with a 10-minute actor cache
  - Inbound media attachments are mapped to Note attachments and rewritten through the SSRF-guarded `/ap/media?url=…` proxy (image/video/audio, 10 MiB, no redirects, private/loopback hosts blocked)
  - External account linking verifies `http-get` proofs (16+ character challenge present in the actor profile)
- Still planned: real-world Mastodon/Misskey verification against live instances.

### Nostr (priority 1)

- Target: relays, public-key identity.
- Adapter (`adapters/nostr`, v0.4): `go-nostr` SimplePool with configurable relays (`KNOTIA_NOSTR_RELAYS`); kind 0 metadata and kind 1 note reads (NIP-10 reply targets, hashtag/mention tags); NIP-05 resolution.
- Client-signed publishing: `POST /api/v1/nostr/events` verifies event ID + Schnorr signature, requires the author pubkey to match a verified linked Nostr identity, and broadcasts to relays. The server never holds `nsec`; adapter methods that imply server-side signing return 501.
- Ownership proofs (`nostr-signature`): signed event whose content is a 16+ character challenge and timestamp is within 10 minutes.
- Web UI (v0.4): Settings Nostr key panel (NIP-07 extension or browser-stored nsec; generate/import/remove), signed-challenge identity linking, automatic kind 1 cross-posting of public posts and replies to links relays via `POST /api/v1/nostr/events`.
- Client-signed interactions (v0.4): reactions (kind 7), reposts (kind 6) and replies (kind 1 with NIP-10 `e`/`p` tags) on remote Nostr posts from the Web UI.
- Relay sync (`server/nostr`, every 60s): fetches the linked account's kind 3 contact list, ingests followed authors' kind 1 notes into the timeline, and refreshes kind 7 reactions / kind 6 reposts for cached Nostr notes.
- NIP-46 remote signer (v0.4): Settings accepts a `bunker://` URL or NIP-05 identifier and uses `nostr-tools` BunkerSigner (client key kept in localStorage) for pubkey, identity linking and event signing.
- Not yet: manual verification against live relays and a real NIP-46 bunker.

### AT Protocol (phase 2)

- Target: Bluesky and other PDS/AppView services.
- Adapter (`adapters/atproto`, v0.5): profile and post fetch via public AppView; `atproto-did` ownership proofs (handle ↔ DID document bidirectional check via PLC directory / `did:web`); PDS sessions from app passwords (`POST /api/v1/atproto/session`, tokens kept in memory and never returned, automatic refresh); repository writes for posts (facets for hashtags, root/parent reply refs, `embed.record` quotes, 300-character limit), likes, reposts, follows and deletes; Lexicon-aware inbound mapping of facets and quote embeds.
- Web UI (v0.5): Settings AT Protocol card links an identity (DID/handle verification) and creates an app-password PDS session (tokens stay in server memory).
- Planned: full OAuth (DPoP/PKCE) flow, record replacement/editing.

### Matrix / RSS / Atom (future)

Matrix is a messaging protocol, not an SNS protocol; integration will focus on public rooms, communities and events. RSS/Atom feeds are read-only timeline sources. Both fit behind the same adapter contract.

## 7. KNP — KNOTIA Network Protocol

KNOTIA's own federation protocol. KNP handles:

- instance-to-instance communication,
- user/profile distribution,
- post, reply and reaction delivery,
- follow relationship synchronization,
- delete/update notifications,
- server-to-server authentication,
- retries on delivery failure.

Transport: HTTPS. Payload: JSON. Signatures: standard public-key cryptography. KNP is specified in `specifications/federation/`. It is intentionally separate from external protocol adapters so changes to external protocols do not affect the core.

### 7.1 KNP v0.1 (implemented)

`server/knp` implements the first version of KNP:

- **Instance identity**: Ed25519 instance key pair persisted at `var/knp-key.json` (configurable via `KNOTIA_KNP_KEY_FILE`), public key published at `/knp/v1/keys/main` and in discovery.
- **Discovery**: `GET /.well-known/knotia` returns version, instance URL, domain, keyId, publicKey, inbox and capabilities.
- **Authentication**: HTTP Signatures on inbox requests (`(request-target) host date digest content-type`, 5-minute clock skew, SHA-256 digest) plus an embedded activity signature over canonical activity JSON.
- **Endpoints**: signed `/knp/v1/inbox`, `/knp/v1/users/{idOrHandle}`, `/knp/v1/objects/{id}` (public/unlisted local posts only), `/knp/v1/followers/{id}`.
- **Activities**: `Create`, `Update`, `Delete`, `Follow`, `Accept`, `Reject`, `Like`, `EmojiReact`, `Announce`; unknown types are ignored.
- **Inbound processing**: idempotent by activity ID; remote posts cached with provenance (`source.source_instance` = authenticated sender instance); replies, follows and reactions on local posts generate unified notifications.
- **Outbound delivery**: posts fan out to remote followers (and to the origin instance when replying to a remote KNOTIA post); follows, reactions and deletes are delivered and recorded in the delivery log.
- **Attribution**: the sender instance is derived from the HTTP Signature `keyId` origin via its discovery document; inbound activities may not claim a local account as actor.
- **Not yet implemented** (v0.2): persistent delivery queue with retries, key rotation grace period, server-level capability registry, followers collection sync.

## 8. Identity & Data Integrity

- Linking requires **proof of ownership**:
  - ActivityPub: verifiable response from the target account,
  - Nostr: signature by the account's public key,
  - AT Protocol: DID / handle verification.
- KNOTIA verifies the proof before marking a linked identity verified.
- Imported posts keep original provenance fields; KNOTIA does not rewrite external content.
- Deletion and editing are propagated where the source protocol permits; limitations are surfaced to users.

## 9. Security & Privacy

- **Visibility is never widened.** Non-representable visibilities are refused.
- **Private keys are not required to be held by the server.** External signing is the preferred model, especially for Nostr.
- Secrets (tokens, relay credentials, keys) are not converted or copied across protocols.
- Delivery failures never fall back to a broader audience.

## 10. Current Implementation Status (v0.1)

Implemented:

- Domain model for accounts, linked identities, posts, reactions, follows, notifications, deliveries.
- In-memory store with timeline, search, reactions summary, follows, notifications, deliveries.
- Capability Manager with native KNOTIA capability set and privacy refusal.
- Identity Resolver identifier parsing and profile fetch via adapters.
- Object Mapper with provenance preservation and deterministic canonical IDs for remote objects.
- Activity Router: native posting with fan-out to linked identities, replies (local + cross-protocol), likes, emoji reactions with lossy fallback, reposts, follows, deletion.
- KNP v0.1: instance keys, discovery, HTTP + activity signatures, signed inbox, inbound activity application, outbound delivery to remote followers/instances, remote follow, update/delete propagation.
- ActivityPub federation v0.3: WebFinger, per-account actors with RSA keys, signed inbox/outbox/followers/following/objects endpoints, inbound activities, outbound Create/Delete/Accept to remote ActivityPub followers.
- Authentication & authorization: PBKDF2-HMAC-SHA256 passwords, WebAuthn passkeys (registration/login/list/delete; credentials persisted per account; RP ID/origins from `KNOTIA_RPID` / `KNOTIA_RP_ORIGINS`), sessions (HttpOnly cookie or Bearer), API tokens, first account = admin, account-ownership checks on write endpoints.
- Persistence: atomic JSON state snapshot (`KNOTIA_STATE_FILE`, default `var/state.json`) saved periodically and on shutdown (contains password/token hashes). When `KNOTIA_DATABASE_URL` is set, the same snapshot is stored in PostgreSQL (`knotia_state` table) instead.
- Real-time updates: Server-Sent Events at `GET /api/v1/stream` (refresh events after mutations).
- Hardening: login/registration rate limiting (sliding window, 429 + `Retry-After`), KNP delivery retry queue (1m/5m/30m backoff, `attempts`, `next_attempt_at`, `dead_letter`) with `GET /api/v1/deliveries?dead_letter=1` for operators.
- Admin console: `/api/v1/admin/*` (admin role required) — overview stats, users and role changes (last-admin guard), federation policy (`open` or `allowlist` with `blocked`/`allowed` instance domains, enforced on KNP and ActivityPub inbound and outbound traffic), delivery/dead-letter log with filters; Web UI "管理" view with overview/users/federation/deliveries/reports/audit tabs.
- Moderation & audit (v0.6): user reports (`POST /api/v1/reports`, target post or account), admin report list/resolve/dismiss, admin post removal, account disable/enable (revokes session auth and blocks login via `403 account_disabled`), and an append-only admin audit log.
- Discovery (v0.6): search returns posts, local accounts and tag counts with `protocol` and `scope=local|all` filters; notifications expose per-protocol `groups` (`total`/`unread`) and support `?protocol=` filtering.
- HTTP API (REST) + CORS + JSON error codes.
- Adapter contract and registry; adapters for ActivityPub (native federation + reads), AT Protocol (AppView reads, DID/handle proofs, PDS sessions and repository writes), Nostr (relay pool reads, NIP-05, ownership proofs, client-signed event broadcasting).
- Demo seed flag (`-demo`) simulating a unified timeline.

Not yet implemented (see roadmap): normalized PostgreSQL schema / full-text search, KNP key rotation grace period, AT Protocol OAuth/DPoP, media upload, advanced abuse protection.
