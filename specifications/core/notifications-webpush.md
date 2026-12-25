# KNOTIA Core — Web Push Notifications

- Spec: `core/notifications-webpush`
- Version: 0.2 (v0.8.77)

Web Push lets KNOTIA deliver notifications to browsers and installed PWAs while
the app is closed. Delivery uses VAPID (RFC 8292) and aes128gcm payload
encryption (RFC 8291), implemented with the Go standard library only.

## 1. Keys and configuration

- VAPID P-256 keys are generated automatically on first use
  (`GET /api/v1/push/config` / subscription) and stored in the state snapshot
  (`web_push_vapid_public_key`, `web_push_vapid_private_key`). The state
  persister is invoked immediately after generation so keys survive restarts.
- Admin settings group 通知・Web Push:
  - `web_push_enabled` (env `KNOTIA_WEB_PUSH_ENABLED`, default `true`):
    disabling stops new subscriptions and sends; existing subscriptions are
    kept.
  - `web_push_vapid_subject` (env `KNOTIA_WEB_PUSH_SUBJECT`): VAPID `sub`
    claim (`mailto:` or `https://`). Default `mailto:admin@<domain>`.

## 2. Model and persistence

- `model.PushSubscription`: `id`, `account_id`, `endpoint`, `p256dh`, `auth`,
  `user_agent`, `created_at`, `last_used_at`, `failure_count`.
- `model.PushPreference`: `account_id`, `types` (map of type → bool; missing
  types default to enabled), `updated_at`.
- Known preference types (`model.PushPreferenceTypes`): `follow`, `reply`,
  `mention`, `like`, `reaction`, `repost`, `direct_message`, `poll_vote`,
  `scheduled_post`, `feedback_update`, `login_alert`.
- Snapshot fields: `push_subscriptions`, `push_preferences`,
  `web_push_vapid_public_key`, `web_push_vapid_private_key`.
- Subscriptions are unique per account+endpoint (re-subscribing updates keys in
  place) and capped at 20 per account.

## 3. API

All endpoints require an authenticated account.

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/push/config` | `{ "enabled", "public_key"?, "subject"? }` |
| `GET` | `/api/v1/push/subscriptions` | `{ "subscriptions": [{ id, endpoint, user_agent, created_at, last_used_at, failure_count }], "count" }` |
| `POST` | `/api/v1/push/subscriptions` | `{ "endpoint", "keys": { "p256dh", "auth" }, "user_agent"? }` → `201 { "subscription", "count" }` |
| `DELETE` | `/api/v1/push/subscriptions/{id}` | Remove own subscription (`204`, `404` otherwise) |
| `GET` | `/api/v1/push/preferences` | `{ "types": { ...all 11 types... }, "updated_at"? }` |
| `PUT` | `/api/v1/push/preferences` | `{ "types": { key: bool } }` (validated, merged) → effective map |
| `POST` | `/api/v1/push/test` | Send test notification synchronously → `{ "sent", "failed", "removed", "subscriptions" }` |

Validation: endpoint must be an absolute `https://` URL (http allowed only for
localhost/127.0.0.1/::1 in development), with no userinfo; `p256dh` must decode
to an uncompressed P-256 public key (65 bytes) and `auth` to 16 bytes.
Returned errors: `400 invalid_input`, `503 push_disabled`, `404 not_found`.

## 4. Delivery

- `store.Memory.AddNotification` invokes a notification hook outside the store
  lock. The API server installs `handleNotificationPush` in `api.New`.
- The hook checks `web_push_enabled`, the recipient's preference for
  `notification.type` and existing subscriptions, then sends asynchronously
  (10 s per subscription, 20 s total) without blocking the originating request.
- Payload JSON: `{ title, body, url: "/?view=notifications", tag, icon,
  badge }`. Bodies are generic summaries (actor + event type); post and DM
  content is not included. `login_alert` notifications use their summary
  (login method and client IP) as the body.
- A 404/410 response deletes the subscription; success updates `last_used_at`
  and resets `failure_count`; other failures increment `failure_count`.

## 5. Web client

- Settings → 通知・Web Push shows browser permission, whether this device is
  registered, enable/disable controls, test notification, per-event toggles,
  and the registered device list with per-device deletion.
- Enabling requests `Notification.requestPermission()`, subscribes via
  `PushManager.subscribe` with the VAPID public key and posts the subscription
  to the server. Disabling unsubscribes the browser and deletes matching server
  records.
- `web/static/sw.js` handles `push` (`showNotification`) and
  `notificationclick` (focus an existing same-origin window or open the target
  URL). `/?view=notifications` opens the notifications view after login.
- The notifications view includes a 通知設定 button that opens the settings
  section.
