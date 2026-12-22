# KNOTIA Core — Feedback Corner & Admin Inbox

- Spec: `core/feedback`
- Version: 0.1 (draft)

## 1. Model

```json
{
  "id": "urn:knotia:feedback:…",
  "account_id": "urn:knotia:user:…",
  "category": "bug",
  "subject": "Crash on home",
  "message": "The app crashes when I open home.",
  "status": "open",
  "admin_reply": "",
  "admin_id": "",
  "created_at": "2026-12-25T12:00:00Z",
  "updated_at": "2026-12-25T12:00:00Z"
}
```

- `category`: `bug`, `feature` or `other` (default `other`).
- `status`: `open`, `in_progress`, `resolved` or `dismissed`.
- `subject` optional ≤ 80 characters; `message` required 1–2000 characters.
- `admin_reply` ≤ 2000 characters.
- Submissions are rate-limited to 10 per account per hour.

## 2. User API (auth required)

| Method | Path | Description |
| --- | --- | --- |
| `POST` | `/api/v1/feedback` | `{ "category", "subject", "message" }` → `201 { "feedback" }`; creates an `open` submission; excessive submissions → `429 rate_limited` with `Retry-After` |
| `GET` | `/api/v1/feedback` | The caller's own submissions, newest first: `{ "feedback", "count" }` (includes `status` and `admin_reply`) |

## 3. Admin API (admin only)

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/admin/feedback?status=&category=` | All submissions newest first with `reporter` (`id`, `username`, `handle`, `display_name`, `avatar_url`), `count`, `open_count`, `total`; unknown filter values → `400` |
| `PATCH` | `/api/v1/admin/feedback/{id}` | `{ "status"?, "admin_reply"? }`; at least one field; updates `admin_id`/`updated_at`, writes audit `feedback.update`, creates a `feedback_update` notification for the submitter (with `feedback_id`) when the submitter is not the acting admin and something changed |

`GET /api/v1/admin/overview` includes `feedback_open` (count of `status = open`
submissions).

## 4. Notifications

Feedback updates create a notification:

```json
{
  "type": "feedback_update",
  "feedback_id": "urn:knotia:feedback:…",
  "actor": { "…": "admin author snapshot" },
  "summary": "フィードバックの対応が更新されました",
  "read": false
}
```

Single notification read: `POST /api/v1/notifications/{id}/read` marks one
notification owned by the caller as read (`204`; other accounts / unknown →
`404`).

## 5. Web UI

- 左ナビ「フィードバック」: category chips (改善要望 / 不具合報告 / その他),
  optional subject, message textarea with character counter, submit button, and
  the caller's submission history with status badge and admin reply.
- Admin console → フィードバック: filter by status/category, show reporter,
  subject, message, status `<select>` that updates immediately, admin reply
  textarea + 返信を保存; sidebar label shows the open feedback count.
- Admin console → 概要: stat card for 未対応フィードバック.
- Notifications: `feedback_update` notifications show an 「開く」 button to the
  feedback view; unread notifications have a 「既読」 action.

Implementation: `server/model/feedback.go`, `server/store/feedback.go`,
`server/api/feedback.go`, Web UI `+page.svelte`.
