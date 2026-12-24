# KNOTIA Core — Instance Announcements

- Spec: `core/announcements`
- Version: 0.1 (draft)

## 1. Model

```json
{
  "id": "urn:knotia:announcement:…",
  "title": "Maintenance",
  "body": "We will restart at 23:00.",
  "active": true,
  "created_by": "urn:knotia:user:…",
  "created_at": "2026-12-25T12:00:00Z",
  "updated_at": "2026-12-25T12:00:00Z",
  "publish_at": "2026-12-25T18:00:00Z",
  "expires_at": "2026-12-26T00:00:00Z"
}
```

- `title` 1–80 characters; `body` 1–1000 characters.
- `active` defaults to `true`; `active=false` is a draft and is never shown.
- `publish_at` (v0.8.61) is optional RFC 3339; empty string on update clears
  it. An active announcement is scheduled until `publish_at`, then published
  automatically.
- `expires_at` is optional RFC 3339; expiry in the past (or empty on update
  clears it). When both are set, `expires_at` must be after `publish_at`.
- An announcement is shown when `active && (publish_at is empty or now >=
  publish_at) && (expires_at is empty or now < expires_at)`. `StateAt(now)`
  classifies it as `draft`, `expired`, `scheduled` or `active`.
- A periodic sweep (every 30 s via `ProcessDueScheduled`) and active-list
  requests detect newly due scheduled announcements and publish an SSE refresh
  event on topic `announcements`.

## 2. API

| Method | Path | Auth | Description |
| --- | --- | --- | --- |
| `GET` | `/api/v1/announcements` | account | Active, non-expired announcements `{ "announcements", "count" }` |
| `GET` | `/api/v1/admin/announcements` | admin | All announcements newest first plus server `now` |
| `POST` | `/api/v1/admin/announcements` | admin | `{ "title", "body", "active"?, "publish_at"?, "expires_at"? }` → `201 { "announcement" }`; audit `announcement.create` (state appended when not active) |
| `PATCH` | `/api/v1/admin/announcements/{id}` | admin | Update any of `title`, `body`, `active`, `publish_at`, `expires_at` (empty string clears a timestamp) → `200 { "announcement" }`; audit `announcement.update`; no fields → `400` |
| `DELETE` | `/api/v1/admin/announcements/{id}` | admin | Delete (`204`; audit `announcement.delete`) |

Announcement changes publish an SSE refresh event (`topic: announcements`).

## 3. Web UI

- Admin console → お知らせ: create/edit inline form (title, body, scheduling
  `publish_at` and expiry via `datetime-local`, active checkbox), list with
  state badge (下書き / 予約公開 / 公開中 / 期限切れ), created/scheduled/expiry
  times, body preview, and 有効化/無効化・編集・削除 actions.
- Logged-in users see active announcements as dismissible banners at the top of
  the main column (title + body + ×). Dismissed IDs are stored in
  `localStorage` (`knotia-dismissed-announcements`) per browser.
- Announcements are loaded at login and refreshed via SSE.

Implementation: `server/model/announcement.go`,
`server/store/announcements.go`, `server/api/announcements.go`, Web UI
`+page.svelte`.
