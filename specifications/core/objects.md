# KNOTIA Core — Objects

- Spec: `core/objects`
- Version: 0.1 (draft)

## 1. Post

Native KNOTIA posts are KNOTIA objects; remote posts are stored with provenance.

```json
{
  "id": "urn:knotia:post:01…",
  "author": {
    "protocol": "knotia",
    "id": "urn:knotia:user:01…",
    "handle": "@suiren@social.example",
    "display_name": "Suiren",
    "local_account_id": "urn:knotia:user:01…"
  },
  "content": "Hello, Social Web!",
  "visibility": "public",
  "created_at": "2026-12-22T12:00:00Z",
  "in_reply_to": null,
  "attachments": [],
  "tags": [],
  "source": {
    "protocol": "knotia",
    "canonical_object_id": "urn:knotia:post:01…",
    "source_object_id": "urn:knotia:post:01…",
    "source_author_id": "urn:knotia:user:01…",
    "source_instance": "social.example",
    "original_timestamp": "2026-12-22T12:00:00Z",
    "received_timestamp": "2026-12-22T12:00:00Z"
  }
}
```

### 1.1 Fields

| Field | v0.1 | Notes |
| --- | --- | --- |
| Text post | yes | |
| Image attachments | yes | Local uploads up to 25 MiB served at `/media/{id}`; remote URLs also allowed |
| Video / audio attachments | yes | MP4/WebM video and MP3 audio uploads; rendered with native players |
| Reply (`in_reply_to`) | yes | Canonical post ID of parent |
| Quote post (`quoted_post_id`) | yes | Quoted post embedded in API views; visibility clamped to the quoted post; `quoted_snapshot` carries a copy over KNP |
| Repost | interaction record | |
| Like / Emoji reaction | interaction record | |
| Poll | yes | `poll` on the post: 2–4 options, optional `multiple`, optional `expires_at`; one ballot per account (secret ballot) |
| Hashtag / Mentions | yes | `tags`, `mentions` |
| Custom emoji | yes | `emoji_urls` maps federated custom emoji shortcodes to image URLs (ActivityPub Emoji tags / KNP emoji_urls); local catalog renders :shortcode: |
| Thread | reply chains | |
| Content warning | yes | |

### 1.2 Polls (v0.9)

```json
{
  "poll": {
    "id": "urn:knotia:poll:…",
    "options": [{ "id": "urn:knotia:opt:…", "text": "Go", "votes": 2 }],
    "multiple": false,
    "expires_at": "2026-12-23T12:00:00Z",
    "created_at": "2026-12-22T12:00:00Z"
  }
}
```

- Polls are created with `POST /api/v1/posts` (`poll.options` 2–4 entries, max
  80 chars each, unique; `poll.multiple`; `poll.expires_in` seconds, 60 s–30
  days, 0 = no expiry). A poll-only post may have empty `content`.
- `POST /api/v1/posts/{id}/poll/vote` with `option_ids` (or `option_id`): one
  ballot per account per poll; single-choice polls require exactly one option;
  voting on an ended poll returns `409 poll_closed`, a second ballot returns
  `409 already_voted`, unknown options return `400 invalid_input`.
- Ballots are secret: API responses expose aggregate counts and the caller's own
  selections (`viewer_poll.my_votes`) only. Polls appear in `postView` as
  `poll` plus `viewer_poll: { total_votes, expired, my_votes }`.
- Federation: KNP carries the poll inside the post object. ActivityPub maps a
  poll to an ActivityStreams `Question` (`oneOf` for single choice, `anyOf` for
  multiple, `endTime`, option `replies.totalItems`); inbound `Question` objects
  are stored as polls. Adapter delivery to protocols without poll support is
  recorded as `refused`. Outbound vote federation is not implemented yet.

### 1.3 Quote posts (v0.9)

- `quoted_post_id` on `POST /api/v1/posts` references an existing non-deleted
  post; content may be empty for a quote-only post.
- Effective visibility is `narrower(requested, quoted.Visibility)` so a quote
  can never expose a narrower post to a wider audience.
- API views include `quoted_post` (the quoted post view); KNP delivery embeds a
  `quoted_snapshot` copy for remote instances that do not store the original;
  ActivityPub Note objects carry `quote`; AT Protocol records use
  `embed.record` when the quoted post comes from AT Protocol.

### 1.4 Edit history (v0.8.2)

Every edit of a native post that changes `content`, `content_warning` or
`attachments` first appends a snapshot of the previous version:

```json
{
  "id": "urn:knotia:rev:…",
  "post_id": "urn:knotia:post:…",
  "content": "previous text",
  "content_warning": "…",
  "attachments": [],
  "poll": null,
  "editor_account_id": "urn:knotia:user:…",
  "created_at": "2026-12-23T12:05:00Z"
}
```

- `GET /api/v1/posts/{id}/revisions` returns
  `{ "revisions": [ … ], "count": n }`, newest revision first.
- Public posts are readable without authentication. For `unlisted`,
  `followers`, `mentioned` and `private` posts only the owning account (or an
  admin) may read the history (`401` unauthenticated, `403` other accounts).
- Revisions are persisted in the state snapshot (`post_revisions`) and are not
  federated.
- The Web UI exposes the history from the "編集済み" label on edited posts.

### 1.5 Edit-window policy (v0.8.12)

`KNOTIA_EDIT_WINDOW` accepts a Go duration string (for example `24h` or
`1h30m`). When set to a positive duration, editing (including poll edits and
closing a poll) a native post whose `created_at` is older than the window
returns `403` with error code `edit_window_expired`. The check only applies to
posts owned by the caller; other owners still receive the normal `403`
forbidden response. Unset, empty, zero or invalid values keep edits unlimited
(invalid values log a startup warning).

## 2. Provenance

Every object carries `source`:

| Field | Description |
| --- | --- |
| `protocol` | Origin protocol (`knotia`, `activitypub`, `nostr`, `atproto`, …) |
| `canonical_object_id` | KNOTIA identifier of the object |
| `source_object_id` | Identifier in the source protocol (object IRI, event ID, AT URI) |
| `source_author_id` | Author identifier in the source protocol |
| `source_instance` | Origin instance / relay / PDS |
| `original_timestamp` | Timestamp assigned by the source |
| `received_timestamp` | Timestamp KNOTIA ingested the object |
| `signature_reference` | Reference to the source signature (e.g. HTTP Signature, Nostr sig, CID) |

Rules:

1. KNOTIA must not rewrite an external post into a native-looking object.
2. For remote objects, `canonical_object_id` is derived deterministically from `(protocol, source_object_id)`.
3. The raw original payload is retained internally for verification and re-mapping.

## 3. Visibility

| Value | Meaning |
| --- | --- |
| `public` | Public post |
| `unlisted` | Public, excluded from public timelines |
| `followers` | Followers only |
| `mentioned` | Limited to mentioned recipients |
| `private` | Private / direct |

Ordering: `public < unlisted < followers < mentioned < private`.

**Privacy rule:** an object may be delivered to a target protocol only if that protocol's capability set includes the object's effective visibility (or a narrower one it can express). Otherwise delivery is refused. Replies must use an effective visibility not broader than the parent post's visibility.


## Posting targets

`POST /api/v1/posts` accepts an optional `targets` array that restricts where a
new post is delivered:

- Accepted values: `knotia`, `activitypub`, `nostr`, `atproto`, `concrnt`,
  `matrix`. Unknown values are rejected with `400 invalid_input`.
- Omitted or empty `targets` keeps the legacy fan-out (native KNOTIA/KNP,
  verified linked identities and ActivityPub).
- `knotia` enables KNP delivery; `activitypub` enables ActivityPub actor /
  follower / relay delivery; `atproto` (and other linked identities) are only
  attempted when their protocol is selected.
- The native post record is still stored for server-side targets. Client-side
  destinations (`nostr`, `concrnt`, `matrix`) can be used without creating a
  native post when they are the only selected targets.
- Nostr can be used without per-user credentials through the instance bridge
  (see `interoperability/nostr.md`). AT Protocol is configured per user
  (verified linked Identity + PDS session; see `interoperability/atproto.md`)
  and has no server-level shared bridge; personal Nostr keys still take
  precedence over the Nostr bridge.
- The Web composer exposes a multi-select destination control (「すべて」 or
  any combination of KNOTIA / ActivityPub / Nostr / AT Protocol / Concrnt /
  Matrix), persists the selection in browser `localStorage`, and reports a
  per-target success/failure result list. The timeline protocol filter is a
  separate single-select control displayed above the timeline.


## Post deletion propagation

Deleting a native post (`DELETE /api/v1/posts/{id}`) propagates deletion to
linked destinations:

- KNOTIA/KNP and ActivityPub followers receive `Delete` activities (existing
  behavior).
- Linked AT Protocol posts (`app.bsky.feed.post` records recorded as publish
  deliveries with the post ID) are deleted with
  `com.atproto.repo.deleteRecord` using the author's in-memory PDS session.
- Nostr notes published through the instance bridge (kind 1 signed by the
  bridge key) receive a NIP-09 kind 5 deletion event signed by the bridge key
  with `e` tags for the target event IDs.
- Browser-held crossposts (personal Nostr notes, Concrnt delete documents,
  Matrix messages) are tracked with authenticated post crosspost records:
  - `POST /api/v1/posts/{id}/crossposts` registers `{protocol, remote_id,
    target}` for `nostr`, `concrnt` or `matrix` (owner only; duplicate
    registrations are idempotent).
  - `GET /api/v1/posts/{id}/crossposts` lists them for the owner.
  - On deletion the browser signs a NIP-09 kind 5 event with the user's Nostr
    key for personal Nostr notes, a Concrnt delete document
    (`https://schema.concrnt.net/delete.json`) with the user's Concrnt key, or
    a Matrix redaction event with the browser-held Matrix token.
- `DELETE /api/v1/posts/{id}?results=1` returns `200 {post_id, deleted,
  deliveries}` with server-side delete delivery results; the default response
  remains `204 No Content`. The Web UI shows linked-service success/failure
  results after deleting.
- Cross-service deletion is best-effort: relays, remote servers and Matrix
  homeservers may reject or ignore deletion requests; failures are reported in
  the result list and delivery log.
- **Standalone crosspost hub (v0.8.38):** posts sent to Nostr/Concrnt/Matrix
  without creating a native KNOTIA post are registered with
  `POST /api/v1/crossposts` (idempotent per account+protocol+remote_id).
  `GET /api/v1/crossposts` lists every crosspost registered by the account
  (including linked `post_id`), `DELETE /api/v1/crossposts/{id}` removes the
  registry entry, and `POST /api/v1/crossposts/{id}/delete` deletes
  bridge-signed Nostr notes server-side with NIP-09. Crosspost views expose
  `post_id` and `server_delete` (true only when the target bridge pubkey
  matches the current instance bridge). The Web UI 「クロスポスト」 view deletes
  personal Nostr with browser NIP-09, Concrnt with a client-signed delete
  document, Matrix with the browser access token, and bridge Nostr via the
  server endpoint.
