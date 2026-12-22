# KNOTIA Core — Drafts & Scheduled Posts

- Spec: `core/drafts`
- Version: 0.1 (draft)

## 1. Model

```json
{
  "id": "urn:knotia:draft:…",
  "account_id": "urn:knotia:user:…",
  "content": "…",
  "content_warning": "…",
  "visibility": "public",
  "attachments": [{ "url": "/media/…", "media_type": "image/png" }],
  "quoted_post_id": "urn:knotia:post:…",
  "poll": { "options": ["Yes", "No"], "multiple": false, "expires_in": 3600 },
  "scheduled_at": "2026-12-25T09:00:00Z",
  "status": "scheduled",
  "error": "",
  "created_at": "2026-12-24T12:00:00Z",
  "updated_at": "2026-12-24T12:00:00Z"
}
```

- `status` is `draft`, `scheduled` or `failed`.
- `poll` stores the definition only; option IDs, votes and the actual expiry are
  created when the draft is published (`expires_in` seconds from publish time).
- Attachments follow DM/post rules: up to 4, each an `http(s)` URL or an
  existing local `/media/{id}`; description ≤ 300 characters.
- `quoted_post_id` must reference a non-deleted post at save time.
- `scheduled_at` is optional RFC 3339 in the future (at most 366 days ahead).
  A draft with `scheduled_at` has status `scheduled`; otherwise `draft`.
- Content is trimmed; at least one of content (≤ 5000 characters), attachments,
  poll or quoted post is required.

## 2. API (auth required; drafts are private to the owner)

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/drafts?status=draft\|scheduled\|failed` | List the caller's drafts/scheduled posts, most recently updated first |
| `POST` | `/api/v1/drafts` | Create a draft/scheduled post (`201 { "draft" }`) |
| `GET` | `/api/v1/drafts/{id}` | Fetch one owned draft (`404` for other accounts) |
| `PUT` | `/api/v1/drafts/{id}` | Replace content/visibility/attachments/quote/poll/schedule (`200 { "draft" }`) |
| `DELETE` | `/api/v1/drafts/{id}` | Delete an owned draft (`204`) |
| `POST` | `/api/v1/drafts/{id}/publish` | Publish immediately through the normal post pipeline (federation deliveries included) and delete the draft (`201 { "post", "deliveries" }`) |

Publishing builds the poll at publish time and calls the Activity Router's
`CreatePost`, so visibility rules, quote clamping, media validation and all
adapter deliveries behave exactly like a normal post.

## 3. Scheduler

The server runs `ProcessDueScheduled` at startup and every 30 seconds:

- Selects `status = scheduled` drafts with `scheduled_at <= now` (earliest
  first).
- On success: creates the post, deletes the draft, creates a `scheduled_post`
  notification for the owner and publishes SSE refresh events for posts and
  drafts.
- On failure (for example a deleted quoted post or attachment): keeps the
  draft with `status = failed` and `error` populated; the user can edit it
  (which resets the status), retry publishing, or delete it.

## 4. Web UI

- Composer: 「予約日時」 (`datetime-local`), 「下書き保存」 and 「予約投稿」
  buttons; editing a draft shows 「下書きを編集中」 and 「編集をやめる」.
- Left navigation 「下書き・予約」 with a count badge lists drafts and
  scheduled posts with status, scheduled time, content preview, CW,
  attachment/poll/quote hints, error text, and actions: 公開 / 今すぐ公開,
  編集 (loads the draft back into the composer), 削除.
- SSE `drafts` refresh events update the list and badge.

Implementation: `server/model/draft.go`, `server/store/drafts.go`,
`server/api/drafts.go`, scheduler hook in `server/cmd/knotia/main.go`, Web UI
`+page.svelte`.
