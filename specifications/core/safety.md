# KNOTIA Core — Bookmarks, Mutes & Blocks

- Spec: `core/safety`
- Version: 0.1 (draft)

All records in this document are **local to the owning account** and are
persisted in the state snapshot; they are never federated and do not notify
the other party.

## 1. Bookmarks

`POST /api/v1/posts/{id}/bookmark` (auth) saves a non-deleted post for the
caller. The request is idempotent: the first call returns `201` with
`{ "bookmarked": true, "created": true, "bookmark": … }`; repeated calls return
`200` with `"created": false`. `DELETE /api/v1/posts/{id}/bookmark` returns
`204` even if no bookmark existed.

`GET /api/v1/bookmarks?limit=50` (auth, max 200) returns the caller's
bookmarks newest first as `{ "posts": [postView…], "count": n }`, skipping
deleted posts and posts hidden by the caller's mutes/blocks.

`postView` includes `"bookmarked": true` when the requesting account has
bookmarked that post (omitted otherwise).

## 2. Mutes

Mute kinds:

- `account` — hides posts and notifications authored by the target actor.
- `keyword` — hides posts whose `content` or `content_warning` contains the
  keyword (case-insensitive substring match).

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/mutes` | `{ "mutes", "accounts", "keywords", "count" }` for the caller |
| `POST` | `/api/v1/mutes` | Create an account or keyword mute (auth) |
| `DELETE` | `/api/v1/mutes/{id}` | Remove a mute owned by the caller (`404` otherwise) |

`POST` body for an account mute accepts `target` (any identifier accepted by
the Identity Resolver) or explicit `actor_id` / `local_account_id` / `handle` /
`display_name` / `protocol`. Self-mutes are rejected (`400`). For a keyword
mute send `{ "kind": "keyword", "keyword": "…" }` (1–100 characters, max 100
keywords per account). Duplicate mutes are idempotent (`200`, `"created":
false`).

Hidden effects: muted actors and keyword matches are removed from timeline
(`home`/`local`/`global`), search posts/accounts, trends, feed items, account
post listings, notifications (actor match) and bookmarks. Other accounts are
unaffected.

## 3. Blocks

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/blocks` | `{ "blocks", "count" }` for the caller |
| `POST` | `/api/v1/blocks` | Create a block (same actor body as account mutes; self-block `400`, duplicates idempotent) |
| `DELETE` | `/api/v1/blocks/{id}` | Remove a block owned by the caller (`404` otherwise) |

A block is **bidirectional** for content hiding: the blocker's listings hide
the blocked actor, and the blocked actor's listings hide the blocker (the
reverse direction is resolved when the blocked actor is a local account).

Interactions crossing a block in either direction are refused with
`403 { "error": { "code": "blocked" } }`:

- Follow (`POST /api/v1/follows`)
- Reply (`POST /api/v1/posts/{id}/reply`)
- Like / reaction / repost (`POST /api/v1/posts/{id}/{like|react|repost}`)
- Poll vote (`POST /api/v1/posts/{id}/poll/vote`)
- Bookmarking a blocked author's post
- Viewing a blocked author's post directly (`GET /api/v1/posts/{id}`)

## 4. Web UI

- Post actions: bookmark toggle (active state from `bookmarked`), mute and
  block buttons for other accounts' posts.
- Left navigation: ブックマーク view listing saved posts.
- 設定 → 安全 → ミュート・ブロック: keyword mute form and lists of muted
  accounts, muted keywords and blocked accounts with remove buttons.

Implementation: `server/model/safety.go`, `server/store/safety.go`,
`server/api/safety.go`, Web UI `+page.svelte`.
