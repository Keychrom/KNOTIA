# KNOTIA Core — Bookmarks, Mutes & Blocks

- Spec: `core/safety`
- Version: 0.3 (v0.8.83)

All records in this document are **local to the owning account** and are
persisted in the state snapshot; they are never federated and do not notify
the other party.

## 1. Bookmarks

`POST /api/v1/posts/{id}/bookmark` (auth) saves a non-deleted post for the
caller. The request is idempotent: the first call returns `201` with
`{ "bookmarked": true, "created": true, "bookmark": … }`; repeated calls return
`200` with `"created": false`. An optional JSON body `{ "folder": "…" }`
assigns the bookmark to a folder (trimmed, max 50 characters; empty means
unfiled). Re-bookmarking an existing bookmark with a folder moves it; without
a body the existing folder is kept. `DELETE /api/v1/posts/{id}/bookmark`
returns `204` even if no bookmark existed.

`PATCH /api/v1/bookmarks/{postId}` (auth) accepts `{ "folder": "…" }` and moves
the caller's bookmark to that folder (empty string clears it). It returns
`{ "bookmark": … }`; missing bookmarks (including other accounts') return
`404 not_found`; a missing folder field or a name over 50 characters returns
`400 invalid_input`.

`GET /api/v1/bookmarks?limit=50` (auth, max 200) returns the caller's
bookmarks newest first as `{ "posts": [postView…], "count": n, "total": n,
"folders": [{ "name", "count" }], "unfiled_count": n }`, skipping deleted
posts and posts hidden by the caller's mutes/blocks. Folders are implicit
names derived from bookmarks and sorted by name. `folder=name` filters to that
folder, `folder=` (empty) filters to unfiled bookmarks, and omitting `folder`
returns all bookmarks; folder counts always reflect all visible bookmarks.

`postView` includes `"bookmarked": true` when the requesting account has
bookmarked that post (omitted otherwise). Bookmark-list responses also include
`bookmark_folder` on each post view when the bookmark is in a folder.

## 2. Mutes

Mute kinds:

- `account` — hides posts and notifications authored by the target actor.
- `keyword` — hides posts whose `content` or `content_warning` contains the
  keyword (case-insensitive substring match).
- `thread` — hides a whole conversation (the root post and all replies) from
  timelines, search, trends, feeds, lists, profile listings, bookmarks and
  notifications, and suppresses Web Push notifications for that conversation.
  The mute stores the conversation root in `post_id` (max 200 thread mutes per
  account).

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/mutes` | `{ "mutes", "accounts", "keywords", "threads", "count" }` for the caller |
| `POST` | `/api/v1/mutes` | Create an account, keyword or thread mute (auth) |
| `DELETE` | `/api/v1/mutes/{id}` | Remove a mute owned by the caller (`404` otherwise) |

`POST` body for an account mute accepts `target` (any identifier accepted by
the Identity Resolver) or explicit `actor_id` / `local_account_id` / `handle` /
`display_name` / `protocol`. Self-mutes are rejected (`400`). For a keyword
mute send `{ "kind": "keyword", "keyword": "…" }` (1–100 characters, max 100
keywords per account). For a thread mute send `{ "kind": "thread", "post_id":
"…" }`; the server walks `in_reply_to` links to the earliest stored ancestor
and stores that root as `post_id`, so muting any reply mutes the whole
conversation (`404 not_found` for missing/deleted posts, `400 invalid_input`
when `post_id` is missing). Each entry in `threads` includes a `post_preview`
excerpt of the root post. Duplicate mutes are idempotent (`200`, `"created":
false`).

Thread mutes are resolved through stored reply chains (cycles and missing
ancestors stop the walk). `postView` includes `thread_root_id`, and for the
authenticated viewer `viewer_thread_muted` / `viewer_thread_mute_id` when the
post belongs to a muted conversation. Notifications without a post (follows,
etc.) are unaffected; notifications for a muted conversation remain stored but
are hidden from listings and do not send Web Push.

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
- Left navigation: ブックマーク view listing saved posts with folder chips
  (すべて / 未分類 / each folder with count) and a per-post folder selector
  (未分類, existing folders, ＋ 新しいフォルダを作成… prompt). Bookmarking while
  a folder filter is active assigns the current folder.
- Post action bar: 会話をミュート button (active state toggles back to unmute
  using `viewer_thread_muted` / `viewer_thread_mute_id`).
- 設定 → 安全 → ミュート・ブロック: keyword mute form and lists of muted
  accounts, muted keywords, muted conversations (preview + 解除) and blocked
  accounts with remove buttons.

Implementation: `server/model/safety.go`, `server/store/safety.go`,
`server/api/safety.go`, Web UI `+page.svelte`.
