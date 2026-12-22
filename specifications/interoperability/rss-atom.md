# KNOTIA Interoperability — RSS / Atom

- Spec: `interoperability/rss-atom`
- Version: 0.1 (draft)

RSS and Atom are supported as one-way, public feed sources (subscription) and
as outbound feeds of KNOTIA's public local posts. They are not interactive
social protocols: there is no publish, follow, like or reply delivery into
RSS/Atom.

## 1. Inbound subscriptions

- Any authenticated account can subscribe to a feed URL or a site URL that
  advertises an RSS/Atom feed via `<link rel="alternate">` autodiscovery.
- Supported formats: RSS 2.0 and Atom 1.0. Relative links are resolved against
  the feed URL; HTML in titles/descriptions is converted to plain text.
- Subscriptions are stored with `url` (resolved feed URL), `title`, `site_url`,
  `protocol` (`rss` or `atom`), HTTP cache validators (`etag`,
  `last_modified`) and the last fetch status/error.
- Refresh uses conditional GET (`If-None-Match` / `If-Modified-Since`). The
  background worker refreshes every 15 minutes and on demand via the API.
- Fetching is SSRF-guarded: only publicly routable hosts are allowed by
  default (checked at dial time after DNS resolution, including redirects),
  responses are limited to 2 MiB and at most 5 redirects are followed.
  `KNOTIA_FEEDS_ALLOW_PRIVATE=1` opts in to loopback/private hosts.

### 1.1 Ingestion and provenance

Each entry becomes a `model.Post` with:

- `visibility = public`
- `source.protocol = rss | atom`
- `source.source_object_id = <feed URL>#<guid | id | link>` (a hash is used
  when the entry has no identifier), de-duplicated per feed
- `source.source_author_id = feed:<feed URL>`
- `source.original_timestamp = published (or updated)`
- `source.signature_reference = <feed URL>`
- Author: `protocol = rss | atom`, `display_name = item author or feed title`,
  `instance = site host`
- RSS `<enclosure>`, Media RSS `<media:content>` and Atom
  `<link rel="enclosure">` entries become post attachments (up to 4, preserving
  order, relative URLs resolved): images (`image/*`), audio (`audio/*`) and
  video (`video/*`) are accepted; a missing or `application/octet-stream` type
  is inferred from the URL extension (`.jpg`, `.png`, `.mp3`, `.m4a`, `.ogg`,
  `.mp4`, `.webm`, …). Non-media enclosures (for example PDFs) are ignored.
  Feed categories become hashtag tags.

Imported objects are never rewritten as native KNOTIA posts.

## 2. Outbound feeds

The following endpoints serve public, non-deleted local posts (up to 50,
newest first):

| Endpoint | Content-Type | Scope |
| --- | --- | --- |
| `GET /feed.xml` | `application/rss+xml; charset=utf-8` | Instance local public timeline |
| `GET /atom.xml` | `application/atom+xml; charset=utf-8` | Instance local public timeline |
| `GET /users/{username}/feed.xml` | `application/rss+xml; charset=utf-8` | That account's public posts |
| `GET /users/{username}/atom.xml` | `application/atom+xml; charset=utf-8` | That account's public posts |

Only `visibility = public` posts are exported. `unlisted`, `followers`,
`mentioned` and `private` posts are never included, so feeds cannot widen
visibility. Item links point to `/ap/objects/{postId}`; media attachments are
emitted as RSS `<enclosure>` elements with absolute URLs.

## 3. API

- `GET /api/v1/feeds` — list subscriptions (auth).
- `POST /api/v1/feeds` `{ "url": "…" }` — subscribe; fetches and ingests
  immediately (auth).
- `DELETE /api/v1/feeds/{id}` — remove a subscription (owner or admin).
- `POST /api/v1/feeds/{id}/refresh` — refresh now (owner or admin); returns
  `{ "feed": …, "new_posts": n }`.
- `GET /api/v1/feeds/items?limit=50` — newest ingested RSS/Atom posts (public).
- `GET /api/v1/feeds/opml` — export the caller's subscriptions as OPML 2.0
  (`Content-Type: text/x-opml`, `Content-Disposition: attachment`;
  `xmlUrl` / `htmlUrl` per feed; auth).
- `POST /api/v1/feeds/opml` — import a raw OPML XML body or JSON
  `{ "opml": "<opml …>" }` (auth; body ≤ 512 KiB, ≤ 200 outlines). Every
  `xmlUrl` outline (including nested folders) is subscribed through the normal
  feed fetch; already-subscribed URLs are skipped and per-feed failures are
  returned in `errors`. Response: `{ "imported", "skipped", "errors" }`.

## 4. Status

Implemented in `server/feeds`, `adapters/feeds`, and `server/api/feeds.go`
with tests in `server/feeds/service_test.go` and `server/api/feeds_test.go`.
