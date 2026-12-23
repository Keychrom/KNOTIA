# KNOTIA Core — Account Export & Import (Migration Archive)

- Spec: `core/account-export`
- Version: 0.2 (draft)

## 1. Purpose

A portable JSON archive for backup and migration between KNOTIA accounts or
instances. It deliberately excludes secrets: password hashes, sessions, API
tokens, passkeys and linked-identity proofs are never exported.

## 2. Archive format

```json
{
  "format": "knotia-account-export",
  "version": 2,
  "exported_at": "2026-12-23T18:00:00Z",
  "account": {
    "id": "urn:knotia:user:…",
    "username": "alice",
    "handle": "@alice@social.example",
    "display_name": "Alice",
    "bio": "…",
    "avatar_url": "https://…"
  },
  "posts": [
    {
      "content": "…",
      "content_warning": "…",
      "visibility": "public",
      "created_at": "2026-12-20T12:00:00Z",
      "updated_at": "2026-12-20T12:05:00Z",
      "attachments": [{ "url": "https://…", "description": "alt", "media_type": "image/png" }],
      "tags": [{ "type": "hashtag", "name": "#knotia" }],
      "poll": {
        "options": ["Yes", "No"],
        "multiple": false,
        "created_at": "2026-12-20T12:00:00Z",
        "expires_at": "2026-12-27T12:00:00Z"
      }
    }
  ],
  "media": [
    {
      "id": "media-id",
      "filename": "photo.png",
      "content_type": "image/png",
      "size": 1234,
      "width": 640,
      "height": 480,
      "created_at": "2026-12-20T12:00:00Z",
      "data_base64": "iVBORw0KGgo…"
    }
  ],
  "dm_conversations": [
    {
      "kind": "direct",
      "participants": [
        { "id": "urn:knotia:user:alice", "username": "alice", "handle": "@alice@social.example", "display_name": "Alice" },
        { "id": "urn:knotia:user:bob", "username": "bob", "handle": "@bob@social.example", "display_name": "Bob" }
      ],
      "created_by": "urn:knotia:user:alice",
      "created_at": "2026-12-20T12:00:00Z",
      "updated_at": "2026-12-20T12:01:00Z",
      "messages": [
        {
          "sender_id": "urn:knotia:user:alice",
          "content": "hello",
          "attachments": [{ "url": "/media/media-id", "media_type": "image/png" }],
          "created_at": "2026-12-20T12:00:30Z"
        }
      ]
    }
  ],
  "feeds": ["https://example.com/feed.xml"],
  "timeline_views": [
    { "name": "Tech Mix", "protocols": ["nostr", "rss"] }
  ],
  "following": ["knotia:@bob@social.example", "activitypub:@carol@friend.example"]
}
```

Only non-deleted native posts authored by the exporting account are included.
Following targets use the normal KNOTIA identifier syntax
(`<protocol>:<identifier>`).

## 3. API

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/accounts/me/export` | Download the archive (`Content-Disposition: attachment`, `Cache-Control: no-store`); auth required |
| `POST` | `/api/v1/accounts/me/import` | Restore an archive into the authenticated account; auth required, body ≤ 96 MiB |
| `POST` | `/api/v1/accounts/me/import/remote` | Fetch `GET /api/v1/accounts/me/export` from another KNOTIA instance using `{source_url, token}` and import it; token is never stored/logged; SSRF-guarded |

Import rules:

- `format` must be `knotia-account-export` and `version` may be `1` (legacy)
  or `2` (media + DMs).
- Username and handle are never overwritten. `display_name`, `bio` and
  `avatar_url` are restored when present and valid (`avatar_url` must pass the
  same validation as profile editing).
- Media entries (owned by the exporting account) contain metadata and
  base64 file data. Import restores files into the configured media storage
  under new deterministic IDs (derived from importing account + archive media
  ID, so repeated imports are idempotent), probing image dimensions and
  respecting the 25 MiB per-file and supported content-type rules. Entries
  without data, unsupported types, or imports when media storage is disabled
  are skipped and reported in `errors`. Archive media ID → imported media ID
  mapping is used to rewrite local `/media/{id}` attachments in posts and DMs.
- Posts are recreated as native posts owned by the importing account with new
  IDs, preserving content, CW, visibility, timestamps, attachments (local
  `/media/{id}` remapped to imported media when available, or present on the
  target; plus http/https URLs), tags and polls (option votes reset to 0).
  Imported posts are stored locally without federation delivery or
  notifications. Duplicate posts (same content, timestamp and visibility) are
  skipped.
- DM conversations exported for the account include all local participant
  records, messages (including attachment metadata) and timestamps. Import
  maps the exporting account's participant/sender entries to the importing
  account and resolves other local participants by ID, username or handle.
  Conversations with any unresolved participant (or fewer than two
  participants) are skipped and reported. Direct conversations merge into an
  existing importing-account↔peer conversation; group conversations match by
  kind + title + participant set. Messages are deduplicated by sender mapped
  ID + timestamp + content, imported attachments remap local media URLs, and
  the importing account's read marker is set to the latest message. Limits:
  max 200 media entries, 500 conversations, 10,000 DM messages.
- Feeds are subscribed through the normal feed service; existing URLs for the
  account are skipped, fetch failures are reported and do not abort the import.
- Timeline views are recreated under the same validation rules (max 20 views,
  unique names, allowed protocols); conflicts are skipped.
- Following targets are followed through the normal follow flow; existing
  follows are skipped and per-target failures are reported.
- The response is `{ "account": <accountView>, "imported": { "profile",
  "posts", "posts_skipped", "media", "media_skipped", "dm_conversations",
  "dm_conversations_skipped", "dm_messages", "dm_messages_skipped", "feeds",
  "feeds_skipped", "timeline_views", "timeline_views_skipped", "following",
  "following_skipped" }, "errors": [], "dm_unmatched_peers": ["@bob@old.example"], "source_url": "https://old.example" }`.
  `dm_unmatched_peers` lists distinct unresolved DM participant handles/IDs
  so users know whose accounts must exist on the destination before retrying;
  `source_url` is present for remote handover responses.

### 3.1 Remote handover (v0.8.38)

`POST /api/v1/accounts/me/import/remote` accepts
`{ "source_url": "https://old.example", "token": "ks_..." }` (the full
`/api/v1/accounts/me/export` URL is also accepted). The server validates the
source URL, resolves and checks every dialed IP (blocking loopback, private,
link-local, multicast, unspecified and CGNAT ranges unless
`KNOTIA_HANDOVER_ALLOW_PRIVATE=1`), allows only same-host redirects (max 3),
uses a 90-second timeout and the 96 MiB archive limit, fetches the source
export with `Authorization: Bearer <token>`, and runs the same
`parseAccountArchive` / `importAccountDocument` pipeline as file import.
Authentication failures from the source return `400 source_auth_failed`; other
fetch/status failures return `502 handover_fetch_failed`; invalid source
archives return `400 invalid_source_archive`.

## 4. Web UI

設定 → データ・移行 offers an export button (downloads
`knotia-export-<username>-<YYYYMMDD>.json`), an archive file picker, and a
**リモート引き継ぎ** sub-page that asks for an old KNOTIA instance URL and API
token to import directly. Results are shown in the settings card; unresolved
DM peers are listed with guidance to create/migrate those accounts and retry.

The archive is plaintext JSON: it contains post/media data and local DM
messages. Users should store the downloaded file securely. Secrets (password
hashes, sessions, API tokens, passkeys, linked-identity proofs) remain
excluded. Media files attached to messages from other local accounts are not
exported unless they are owned by the exporting account.

Implementation: `server/api/account_export.go`,
`server/api/account_export_media.go`, `server/api/account_export_dm.go`,
Web UI `+page.svelte`.
