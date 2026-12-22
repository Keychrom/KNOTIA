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
  "expires_at": "2026-12-26T00:00:00Z"
}
```

- `title` 1–80 characters; `body` 1–1000 characters.
- `active` defaults to `true`.
- `expires_at` is optional RFC 3339; expiry in the past (or empty on update
  clears it). An announcement is shown when `active && (expires_at is empty or
  now < expires_at)`.

## 2. API

| Method | Path | Auth | Description |
| --- | --- | --- | --- |
| `GET` | `/api/v1/announcements` | account | Active, non-expired announcements `{ "announcements", "count" }` |
| `GET` | `/api/v1/admin/announcements` | admin | All announcements newest first |
| `POST` | `/api/v1/admin/announcements` | admin | `{ "title", "body", "active"?, "expires_at"? }` → `201 { "announcement" }`; audit `announcement.create` |
| `PATCH` | `/api/v1/admin/announcements/{id}` | admin | Update any of `title`, `body`, `active`, `expires_at` (empty string clears expiry) → `200 { "announcement" }`; audit `announcement.update`; no fields → `400` |
| `DELETE` | `/api/v1/admin/announcements/{id}` | admin | Delete (`204`; audit `announcement.delete`) |

Announcement changes publish an SSE refresh event (`topic: announcements`).

## 3. Web UI

- Admin console → お知らせ: create/edit inline form (title, body, expiry via
  `datetime-local`, active checkbox), list with active badge, created/expiry
  times, body preview, and 有効化/無効化・編集・削除 actions.
- Logged-in users see active announcements as dismissible banners at the top of
  the main column (title + body + ×). Dismissed IDs are stored in
  `localStorage` (`knotia-dismissed-announcements`) per browser.
- Announcements are loaded at login and refreshed via SSE.

Implementation: `server/model/announcement.go`,
`server/store/announcements.go`, `server/api/announcements.go`, Web UI
`+page.svelte`.
