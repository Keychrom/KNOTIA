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
  - `activitypub`: `http(s)` relay actor URL.
  - `atproto`: `http(s)` AppView/relay base URL (trailing slashes trimmed).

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

- Each enabled relay entry is a relay **actor URL**. Before delivering, KNOTIA
  fetches the relay actor document to resolve its inbox (shared inbox is
  preferred when advertised).
- Public native posts are delivered to relay inboxes as `Create` activities;
  edits and deletes are delivered as `Update` and `Delete` when the post is
  public. Deliveries are recorded as normal ActivityPub deliveries and use the
  persistent retry queue on failure; relay inboxes are deduplicated per
  activity.
- **Visibility rule:** unlisted, followers-only, mentioned and private posts
  are never delivered to relays.
- ActivityPub relay follower/subscription handshake (`Follow`/`Accept` with an
  instance actor) is not automated; the admin supplies the relay actor URL and
  KNOTIA delivers public activities to its inbox. Inbound relayed activities
  arrive through the regular ActivityPub inbox endpoint.

### 3.3 AT Protocol

- Enabled entries are AppView/relay base URLs used for public reads (profile
  fetch, post fetch, handle resolution, post reference lookup). Multiple URLs
  are tried in order until one returns a successful response.
- If no URLs are stored or enabled, the public AppView
  (`https://public.api.bsky.app`) is used.

Implementation: `server/api/relays.go`, `server/model/relay.go`,
`server/store/relays.go`, `server/apub/relays.go`,
`adapters/nostr/adapter.go` (`SetRelays`), `adapters/atproto/adapter.go`
(`SetBaseURLs`).
