# KNOTIA Core — Outbound Webhooks

- Spec: `core/webhooks`
- Version: 0.2 (v0.8.81)

Administrators can register outbound HTTP webhooks that receive signed JSON
notifications when instance events occur. Delivery attempts are recorded for
auditing, manual test, and retry.

## 1. Events

| Event | Trigger |
| --- | --- |
| `post.created` | A native post or reply is created via the REST API (`data`: `post_id`, `account_id`, `author_handle`, `author_display_name`, `content`, `visibility`, `protocol`, `in_reply_to`, `created_at`) |
| `account.created` | An account registers directly or is approved (`data`: `account_id`, `username`, `handle`, `display_name`, `role`, optional `approved`) |
| `report.created` | A report is filed (`data`: `report_id`, `target_type`, `target_id`, `reporter_account_id`, `reason`, `created_at`) |
| `report.resolved` | An admin resolves or dismisses a report (`data`: `report_id`, `action`, `status`, `target_type`, `target_id`, `resolution_note`, `resolved_by`) |
| `feedback.created` | Feedback is submitted (`data`: `feedback_id`, `account_id`, `category`, `subject`, `message`, `created_at`) |
| `session.created` | A password, TOTP, recovery-code or passkey login succeeds. `data`: `account_id`, `username`, `handle`, `session_id`, `method` (`password` / `totp` / `recovery_code` / `passkey`), `ip`, `user_agent`, `new_device`, `trusted`, `created_at`. Plaintext session tokens are never included. |
| `session.revoked` | A user revokes one/other sessions or an admin revokes a user's sessions. `data`: `account_id`, `username`, `handle`, `session_id` or `revoked` count, `by_admin`, optional `actor_id`, `current`. |
| `token.created` | An API token is created. `data`: `account_id`, `token_id`, `name`, `prefix`, `scopes`, `allowed_ips`, `created_at`, optional `expires_at`. |
| `token.updated` | An API token is edited via PATCH. Same metadata fields as `token.created`. |
| `token.rotated` | An API token is rotated. Same metadata fields plus `previous_token_id` (the old token ID). |
| `token.revoked` | An API token is revoked by the user or an admin. `data`: `account_id`, `username`, `token_id` or `revoked` count, `name`, `by_admin`, optional `actor_id`. |
| `two_factor.enabled` | TOTP enrollment is confirmed. `data`: `account_id`, `username`, `handle`. |
| `two_factor.disabled` | TOTP is disabled by the user. Same account fields plus `used_recovery_code`. |
| `two_factor.recovery_regenerated` | Recovery codes are regenerated. Same account fields. |
| `two_factor.reset` | An admin resets a user's TOTP state. Same account fields plus `was_enabled`, `by_admin`, `actor_id`. |
| `webhook.test` | Sent only by the test endpoint |

- A webhook subscribes to a non-empty subset of up to 20 events (all 15
  subscribable events are listed above), or `*` to receive all of them
  (including future events).
- Token and 2FA security events never include plaintext API/session tokens,
  passwords or recovery codes; token events carry only metadata. `session.created`
  includes the login IP and User-Agent, so webhook destinations should be trusted.
- `webhook.test` is delivered to the targeted webhook regardless of its
  enabled state or subscriptions and does not update its delivery counters.
- Disabled webhooks never receive events.

## 2. Delivery format

- Method: `POST`, `Content-Type: application/json`,
  `User-Agent: KNOTIA-Webhook/<version>`.
- Body envelope:

```json
{
  "id": "whd_…",
  "event": "post.created",
  "created_at": "2026-12-26T04:00:00Z",
  "instance": "social.example",
  "data": { }
}
```

- Headers:
  - `X-Knotia-Event`: event name
  - `X-Knotia-Delivery`: delivery ID (same as `id`)
  - `X-Knotia-Timestamp`: Unix seconds
  - `X-Knotia-Signature`: `sha256=` + hex HMAC-SHA256 over
    `timestamp + "." + raw_body` using the webhook's secret
- Any `2xx` response is a success. Non-2xx responses and network errors are
  recorded as failures with the HTTP status and a truncated error snippet.
- Timeout is 8 seconds per attempt. Events are fanned out asynchronously and
  one failing webhook does not affect others.

## 3. Storage and limits

- Maximum 50 webhooks.
- URL: `http` or `https`, required host, no fragment, max 2048 characters.
- Name: max 100 characters; defaults to the URL hostname.
- Secret: 8–200 characters; auto-generated (32 random bytes hex) when omitted
  on creation. Secrets are stored in the state snapshot and only returned in
  plain text on creation, secret update via PATCH, or rotate-secret.
- Delivery log keeps the newest 200 entries, including the JSON payload,
  status (`delivered` / `failed`), response code, error, duration, retry link
  (`retry_of`), attempts, and timestamp.
- Webhook counters (`delivery_count`, `failure_count`, `last_delivery_*`)
  exclude `webhook.test`.

## 4. Admin API

All routes require an admin role. Reads use scope `settings.read`; mutations,
test, rotate-secret, and retry use `settings.write`.

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/admin/webhooks` | List webhooks (secret hint only), event catalog, summary `{total, enabled, deliveries, delivered, failed}` |
| `POST` | `/api/v1/admin/webhooks` | Create `{name?, url, secret?, events, enabled?}`; returns `{webhook, secret}` |
| `PATCH` | `/api/v1/admin/webhooks/{id}` | Update `{name?, url?, secret?, events?, enabled?}`; returns `{webhook, secret?}` |
| `DELETE` | `/api/v1/admin/webhooks/{id}` | Delete the webhook (historical deliveries remain) |
| `POST` | `/api/v1/admin/webhooks/{id}/test` | Send `webhook.test` synchronously; returns `{delivery}` |
| `POST` | `/api/v1/admin/webhooks/{id}/rotate-secret` | Generate and store a new secret; returns `{webhook, secret}` |
| `GET` | `/api/v1/admin/webhooks/deliveries` | Delivery log, newest first; filters `webhook_id`, `status=delivered|failed`, `limit` (1–200, default 50) |
| `POST` | `/api/v1/admin/webhooks/deliveries/{id}/retry` | Resend the stored event using the webhook's current URL/secret; returns `{delivery}` with `retry_of` |

Validation failures return `400 invalid_input`; unknown webhooks or deliveries
return `404 not_found`. Audit actions: `webhooks.create`, `webhooks.update`,
`webhooks.delete`, `webhooks.rotate_secret`, `webhooks.test`, `webhooks.retry`.

## 5. Admin console

- Admin console → Webhook tab (visible with `settings.read`): summary tiles,
  secret reveal banner, create form (name, URL, secret, event checkboxes,
  enabled), webhook cards (status, secret hint, URL, events, counters, last
  delivery) with test / toggle / edit / rotate-secret / delete actions, and a
  delivery log filtered by webhook and status with retry for failed entries.
- Reading the secret requires create/rotate; the banner notes it is shown only
  once.
