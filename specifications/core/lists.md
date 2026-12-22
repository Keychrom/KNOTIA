# KNOTIA Core — User Lists

- Spec: `core/lists`
- Version: 0.1 (draft)

## 1. Model

Private, per-account curation lists of local and/or remote actors, used to
build a dedicated timeline of their posts.

```json
{
  "id": "urn:knotia:list:…",
  "account_id": "urn:knotia:user:…",
  "title": "Tech",
  "description": "people worth reading",
  "created_at": "2026-12-25T12:00:00Z",
  "updated_at": "2026-12-25T12:00:00Z"
}
```

Member (actor snapshot captured on add):

```json
{
  "id": "urn:knotia:listmem:…",
  "list_id": "urn:knotia:list:…",
  "author": {
    "protocol": "knotia",
    "id": "urn:knotia:user:…",
    "handle": "@bob@social.example",
    "display_name": "Bob",
    "local_account_id": "urn:knotia:user:…"
  },
  "created_at": "2026-12-25T12:01:00Z"
}
```

Rules:

- Lists are private to the owning account; other accounts get `404`.
- `title` 1–40 characters, `description` ≤ 200 characters.
- Max 50 lists per account, max 500 members per list.
- Duplicate members (same protocol + actor ID/handle/local account) are
  rejected idempotently (`200`, `"created": false`).
- Members may be local accounts or remote actors from any protocol; adding by
  `target` resolves a local KNOTIA account when possible, otherwise stores the
  parsed actor snapshot.

## 2. API (auth required)

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/lists` | List own lists with `member_count`; optional `actor_protocol`, `actor_id`, `actor_handle`, `actor_local_account_id` query returns `contains_member_id` for each list containing that actor |
| `POST` | `/api/v1/lists` | `{ "title", "description" }` → `201 { "list" }` |
| `GET` | `/api/v1/lists/{id}` | `{ "list" }` including `members` |
| `PATCH` | `/api/v1/lists/{id}` | Update `title` and/or `description` |
| `DELETE` | `/api/v1/lists/{id}` | Delete the list and its members (`204`) |
| `POST` | `/api/v1/lists/{id}/members` | Add a member: actor fields (`protocol`, `actor_id`, `local_account_id`, `handle`, `display_name`, `avatar_url`, `instance`) or `target` identifier → `201`/`200 { "member", "created" }` |
| `DELETE` | `/api/v1/lists/{id}/members/{memberId}` | Remove a member (`204`; `404` if not in the list) |
| `GET` | `/api/v1/lists/{id}/timeline?limit=50` | `{ "list", "posts", "count" }` — posts authored by members, newest first, after applying the caller's mute/block filters, truncated to `limit` |

## 3. Timeline matching

Posts are matched to members by comparing the author's protocol-scoped actor
keys (protocol + canonical actor ID, handle, and local account ID). The list
timeline is built from the instance timeline (`store.ListTimeline`) and then
filtered through the viewer's mute/block rules and limited.

## 4. Web UI

- 左ナビ「リスト」: list index with member counts and "+ 新しいリスト"
  (create/edit modal: title + description), and list detail view with title,
  description, member chips with remove `×`, edit/delete actions, and the
  member-post timeline. "← リスト一覧" returns to the index.
- Post action 「リストに追加」 opens a modal listing the caller's lists with
  checkboxes (pre-checked via `contains_member_id`); toggling adds/removes the
  post author immediately.
- Lists and members are persisted in the state snapshot (`lists`,
  `list_members`).

Implementation: `server/model/list.go`, `server/store/lists.go`,
`server/api/lists.go`, Web UI `+page.svelte`.
