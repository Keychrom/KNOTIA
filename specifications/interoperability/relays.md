# KNOTIA Interoperability — Admin-Managed Relays

- Spec: `interoperability/relays`
- Version: 0.1 (draft)

Relays and equivalent external services for ActivityPub, Nostr and AT
Protocol are managed at runtime by instance admins and persisted in the state
snapshot.

## 1. Data model

```json
{
  "id": "urn:knotia:relay:…",
  "protocol": "nostr",          // activitypub | nostr | atproto
  "url": "wss://relay.example",
  "label": "Primary",
  "enabled": true,
  "created_at": "2026-12-22T12:00:00Z"
}
```

- Duplicate `(protocol, url)` entries are rejected (case-insensitive) with
  `409 conflict`.
- URL validation:
  - `nostr`: `ws://` or `wss://` URL with a host.
  - `activitypub`: `http(s)` relay inbox URL (Mastodon / Misskey style, e.g.
    `https://relay.fedibird.com/inbox`). A relay actor URL is accepted and
    converted to the inbox URL advertised by the relay actor document.
  - `atproto`: `http(s)` AppView/relay base URL (trailing slashes trimmed)
    for public reads, or a `ws://` / `wss://` Jetstream endpoint for
    real-time inbound post ingestion.
  - `concrnt`: `http(s)` Concrnt server base URL (trailing slashes trimmed),
    for example `https://ariake.concrnt.net`, used for public reads and
    community timeline ingestion.
  - `matrix`: `http(s)` Matrix homeserver base URL (trailing slashes trimmed),
    for example `https://matrix.org`, used for public room/profile/message
    reads and room ingestion.

## 2. Admin API

All endpoints require an authenticated admin account.

| Method | Path | Body | Description |
| --- | --- | --- | --- |
| `GET` | `/api/v1/admin/relays` | — | List relays (`{ "relays": [...], "count": n }`) |
| `POST` | `/api/v1/admin/relays` | `{ "protocol", "url", "label"?, "enabled"? }` | Add a relay (`201 { "relay": … }`) |
| `PATCH` | `/api/v1/admin/relays/{id}` | `{ "enabled": true|false }` | Enable/disable a relay |
| `DELETE` | `/api/v1/admin/relays/{id}` | — | Remove a relay (`204`) |

Every change is recorded in the audit log with action `relay.add`,
`relay.update` or `relay.delete` and pushed to connected clients via SSE
(`refresh` event, topic `relays`).

## 3. Runtime behavior

### 3.1 Nostr

- The updated list of enabled relay URLs is applied to the Nostr adapter
  immediately (reads, `POST /api/v1/nostr/events` broadcasts, relay sync,
  engagement fetches).
- If no relay records exist for `nostr`, the instance uses
  `KNOTIA_NOSTR_RELAYS` (or the built-in default relays when unset).
- If stored relays exist but all are disabled, the relay list is empty and
  Nostr relay operations report that no relays are configured.

### 3.2 ActivityPub

- Each enabled relay entry is a relay **inbox URL** in the Mastodon / Misskey
  style (for example `https://relay.fedibird.com/inbox`). Before delivering,
  KNOTIA resolves the relay actor document (trying derived actor URL variants
  such as the origin or `/actor` when the configured URL is an `/inbox` URL),
  caches the resolved actor and uses the configured `/inbox` URL as the
  delivery target. If an admin registers a Pleroma / Akkoma-style actor URL
  instead, the stored relay URL is rewritten to the inbox URL advertised by
  the relay actor document.
- **Subscription handshake:** when an ActivityPub relay is added, enabled or
  at server startup, KNOTIA sends a signed Mastodon-compatible relay `Follow`
  from the instance's admin actor to the relay inbox with
  `object = https://www.w3.org/ns/activitystreams#Public` and records a
  `relay_follow` delivery. Disabled/removed relays receive a best-effort
  `Undo` wrapping that Follow (`relay_unfollow`).
- **Subscription lifecycle (v0.8.12):** relay records persist `follow_id`,
  `follow_sent_at` and `accepted_at`. A recent Follow (sent less than 24 hours
  ago) is reused after restart instead of being sent again. After 24 hours the
  Follow is renewed and the previous `accepted_at` is cleared until a new
  `Accept` arrives. An `Accept` activity signed by the enabled relay actor
  whose `object` matches the current Follow ID (string or object `id`) marks
  the relay accepted and records a `relay_accept` delivery. A successful `Undo`
  clears the persisted Follow/Accept state so re-enabling starts a fresh
  subscription. The admin console shows 購読承認済み / 購読承認待ち / 未購読 for
  ActivityPub relays.
- Public native posts are delivered to relay inboxes as `Create` activities;
  edits and deletes are delivered as `Update` and `Delete` when the post is
  public. Deliveries are recorded as normal ActivityPub deliveries and use the
  persistent retry queue on failure; relay inboxes are deduplicated per
  activity.
- **Visibility rule:** unlisted, followers-only, mentioned and private posts
  are never delivered to relays.
- **Inbound relayed activities:** the ActivityPub inbox accepts activities
  whose HTTP Signature belongs to an enabled configured relay actor even when
  the activity's `actor` is the original remote author (the Mastodon relay
  raw-forwarding model). KNOTIA verifies the relay's request signature, fetches
  and uses the original author's actor document, and applies the activity
  normally (`Create`/`Update`/`Delete`/`Announce` etc.). Relay-authored
  `Announce` wrappers (LitePub/FEP-1b12 style) are dereferenced: KNOTIA
  fetches the announced object from its origin and ingests the underlying
  Note/Create as the original author. Signers that are not enabled relay actors
  are rejected with `401 invalid_signature`.

### 3.3 AT Protocol

- Enabled `http(s)` entries are AppView/relay base URLs used for public reads
  (profile fetch, post fetch, handle resolution, post reference lookup).
  Multiple URLs are tried in order until one returns a successful response.
  If no `http(s)` URLs are stored or enabled, the public AppView
  (`https://public.api.bsky.app`) is used.
- Enabled `ws(s)` entries are Jetstream endpoints for real-time inbound post
  ingestion. The background Jetstream service reads a bounded batch per
  connection cycle and stores mapped public posts (cached to the newest 500
  remote AT Protocol posts). If no `ws(s)` relay record exists, the service
  uses `KNOTIA_ATPROTO_JETSTREAM` when set, otherwise the public Jetstream
  endpoint (`wss://jetstream2.us-east.bsky.network/subscribe`). If Jetstream
  relay records exist but all are disabled, ingestion is disabled.

### 3.4 Concrnt

- Enabled entries are Concrnt server base URLs used by the Concrnt adapter for
  server discovery (`.well-known/concrnt`), document/profile/post resolution
  and community timeline reads.
- If no Concrnt relay records exist, `KNOTIA_CONCRNT_SERVERS` (or the default
  public server `https://ariake.concrnt.net`) is used. If relay records exist,
  only enabled server URLs are used for both the adapter and the background
  community timeline ingestion service.
- Changing the enabled list updates the adapter and ingestion service
  immediately; the admin UI links to the protocol documentation at
  https://square.concrnt.net/protocol/.

### 3.5 Matrix

- Enabled entries are Matrix homeserver base URLs used for public profile
  lookup, `publicRooms` discovery and room message reads.
- If no Matrix relay records exist, `KNOTIA_MATRIX_HOMESERVER` (or
  `https://matrix.org`) is used. The access token comes from
  `KNOTIA_MATRIX_ACCESS_TOKEN` / the admin setting; when absent, the adapter
  attempts guest registration on each homeserver (providers may disable it).
- The background Matrix ingestion service reads world-readable / guest-joinable
  public rooms, ingests recent room messages into the timeline (protocol
  `matrix`), dedupes and prunes to the newest 500 cached Matrix posts.
- Read-only room discovery and message preview are exposed at
  `GET /api/v1/matrix/rooms` and `GET /api/v1/matrix/rooms/{roomID}/messages`
  (see `interoperability/matrix.md`). Interactive joining and posting happen
  in the browser with a client-held Matrix access token.

Implementation: `server/api/relays.go`, `server/model/relay.go`,
`server/store/relays.go`, `server/store/retention.go`, `server/apub/relays.go`,
`server/nostr/service.go`, `server/atproto/service.go`,
`server/concrnt/service.go`, `server/matrix/service.go`,
`adapters/nostr/adapter.go` (`SetRelays`), `adapters/atproto/adapter.go`
(`SetBaseURLs`), `adapters/concrnt/concrnt.go` (`SetBaseURLs`),
`adapters/matrix/matrix.go` (`SetBaseURLs`, `SetAccessToken`).
