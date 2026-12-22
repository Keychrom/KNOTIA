# KNOTIA Core — Account Export & Import (Migration Archive)

- Spec: `core/account-export`
- Version: 0.1 (draft)

## 1. Purpose

A portable JSON archive for backup and migration between KNOTIA accounts or
instances. It deliberately excludes secrets: password hashes, sessions, API
tokens, passkeys and linked-identity proofs are never exported.

## 2. Archive format

```json
{
  "format": "knotia-account-export",
  "version": 1,
  "exported_at": "2026-12-23T18:00:00Z",
  "account": {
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
| `POST` | `/api/v1/accounts/me/import` | Restore an archive into the authenticated account; auth required, body ≤ 8 MiB |

Import rules:

- `format` must be `knotia-account-export` and `version` must be `1`.
- Username and handle are never overwritten. `display_name`, `bio` and
  `avatar_url` are restored when present and valid (`avatar_url` must pass the
  same validation as profile editing).
- Posts are recreated as native posts owned by the importing account with new
  IDs, preserving content, CW, visibility, timestamps, attachments (local
  `/media/{id}` only if present, plus http/https URLs), tags and polls
  (option votes reset to 0). Imported posts are stored locally without
  federation delivery or notifications. Duplicate posts (same content,
  timestamp and visibility) are skipped.
- Feeds are subscribed through the normal feed service; existing URLs for the
  account are skipped, fetch failures are reported and do not abort the import.
- Timeline views are recreated under the same validation rules (max 20 views,
  unique names, allowed protocols); conflicts are skipped.
- Following targets are followed through the normal follow flow; existing
  follows are skipped and per-target failures are reported.
- The response is `{ "account": <accountView>, "imported": { "profile",
  "posts", "posts_skipped", "feeds", "feeds_skipped", "timeline_views",
  "timeline_views_skipped", "following", "following_skipped" }, "errors": [] }`.

## 4. Web UI

設定 → データ・移行 offers an export button (downloads
`knotia-export-<username>-<YYYYMMDD>.json`) and an archive file picker that
imports after confirmation. Results are shown in the settings notice banner.

Implementation: `server/api/account_export.go`, Web UI `+page.svelte`.
