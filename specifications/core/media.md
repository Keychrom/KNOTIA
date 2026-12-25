# KNOTIA Core — Media

- Spec: `core/media`
- Version: 0.1 (draft)

Uploaded media (images, video and audio) is stored through a pluggable
backend and served under `/media/{id}`. Media metadata is persisted in the
state snapshot; object bytes live in the configured backend.

## 1. Storage backends

| Backend | Configuration | Notes |
| --- | --- | --- |
| `local` | `KNOTIA_MEDIA_DIR` (default `var/media`) | Files stored as `<id><ext>` with atomic temp-file + rename writes |
| `s3` | `KNOTIA_S3_ENDPOINT`, `KNOTIA_S3_BUCKET`, `KNOTIA_S3_ACCESS_KEY`, `KNOTIA_S3_SECRET_KEY`, `KNOTIA_S3_REGION` (default `us-east-1`), `KNOTIA_S3_PREFIX` (default `knotia/`) | S3-compatible object storage using AWS Signature Version 4 and path-style URLs (`<endpoint>/<bucket>/<prefix><id><ext>`) |

- When `KNOTIA_S3_ENDPOINT` is set, the S3 backend is used; invalid S3
  configuration fails startup. Otherwise local disk storage is used.
- Keys are validated to prevent path traversal; object keys are
  `<media id><extension>` derived from the detected content type.
- Reads and deletes are performed against the active backend. Missing objects
  map to `404 not_found`.

## 2. Upload

`POST /api/v1/media` accepts a multipart field `file` (authenticated):

- Maximum size 25 MiB; content is sniffed with `http.DetectContentType`.
- Allowed types: `image/jpeg`, `image/png`, `image/gif`, `image/webp`,
  `video/mp4`, `video/webm`, `audio/mpeg` (other types return
  `415 unsupported_media_type`).
- Image uploads probe `width`/`height` (JPEG/PNG/GIF via standard decoding,
  WebP via RIFF VP8/VP8L/VP8X headers); unsupported or malformed image data
  stores `0`/omitted dimensions but still succeeds if the content type is
  allowed.
- Response: `201 { "media": Media, "url": "/media/{id}" }`.

```json
{
  "media": {
    "id": "…",
    "account_id": "urn:knotia:user:…",
    "filename": "photo.png",
    "content_type": "image/png",
    "size": 12345,
    "width": 640,
    "height": 480,
    "storage": "s3",
    "created_at": "2026-12-23T12:00:00Z"
  },
  "url": "/media/…"
}
```

## 3. Retrieval and library

- `GET /media/{id}` is public and serves the stored bytes with
  `Content-Type`, `X-Content-Type-Options: nosniff`,
  `Cache-Control: public, max-age=31536000, immutable`, `ETag` and HTTP Range
  support (`http.ServeContent`).
- `GET /api/v1/media` (authenticated) returns the caller's uploads newest
  first: `{ "media": [ { …Media, "url": "/media/…" } ], "count": n,
  "storage": "local" | "s3" | "" }`.
- `DELETE /api/v1/media/{id}` (owner only) removes metadata and the backend
  object. Other accounts receive `403 forbidden`.
- The Web UI exposes a Settings → メディアライブラリ tab showing the backend
  name, previews, filename, type, size, dimensions, timestamp and delete
  action. Deleting media referenced by a post or profile leaves those
  references pointing to a missing object (the confirm dialog warns about
  this).

## 4. Web media viewer (v0.8.40)

- Post attachments open in a fullscreen lightbox (images via click, videos via
  the expand button) with keyboard/button/swipe navigation, zoom (100–400% via
  controls, wheel, double-click, pinch, +/-/0), caption/alt text, download link
  and audio/video playback (v0.8.43).
- Profile pages expose a メディア tab listing image/video thumbnails from the
  loaded posts; each cell opens the lightbox for the whole profile media list.

## 5. Admin media library and cleanup (v0.8.64)

- `GET /api/v1/admin/media` (admin, `settings.read` scope) lists all media newest
  first with query parameters `filter=all|orphan|referenced`, `kind=image|video|audio|other`,
  `q` (whitespace-separated terms matched against id, filename, content type,
  account id/handle/username), `sort=newest|oldest|largest|smallest`,
  `limit` (default 100, max 500) and `offset`. Each item is the stored `Media`
  plus `url`, `referenced`, `kind`, `account_handle` and `account_username`.
  The response is `{ media, count, total, offset, limit, filter, kind, q, sort,
  orphan_count, referenced_count, listed_at }`.
- `GET /api/v1/admin/media/stats` includes `types`: an ordered array of
  `{ kind, count, bytes }` for `image`, `video`, `audio` and `other`.
- `POST /api/v1/admin/media/cleanup` accepts either `older_than_hours` or
  `ids` (deduplicated, max 500). With `ids`, only existing and currently
  unreferenced media are deleted; referenced or missing IDs are counted in
  `skipped`. Both modes require `confirm: true` and step-up re-authentication,
  return `{ mode, deleted, skipped, bytes_freed, stats }`, and are audited as
  `media.cleanup_selected` (ids) or `media.cleanup_orphans` (age).
- Admin UI: the media usage card shows kind chips and a media library with
  search/filter/sort controls, orphan checkboxes, a selection bar with bulk
  deletion, thumbnail rows and previous/next paging. Selection is pruned to
  visible orphans after each reload.
