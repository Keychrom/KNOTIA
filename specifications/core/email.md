# KNOTIA Core — Email Addresses, Login Alerts & SMTP

- Spec: `core/email`
- Version: 0.5 (v0.8.94)

KNOTIA can store a private, verified email address per account and send
login alert emails through an administrator-configured SMTP server.

## 1. SMTP settings

Admin settings group **メール・SMTP**:

| Key | Env | Default | Description |
| --- | --- | --- | --- |
| `smtp_enabled` | `KNOTIA_SMTP_ENABLED` | `false` | Enables email verification and login alert emails. |
| `smtp_host` | `KNOTIA_SMTP_HOST` | `""` | SMTP server hostname. |
| `smtp_port` | `KNOTIA_SMTP_PORT` | `587` | SMTP port (`1`–`65535`). |
| `smtp_security` | `KNOTIA_SMTP_SECURITY` | `starttls` | `starttls`, `tls` (implicit TLS) or `none` (local testing only). |
| `smtp_username` | `KNOTIA_SMTP_USERNAME` | `""` | SMTP AUTH username; empty disables AUTH. |
| `smtp_password` | `KNOTIA_SMTP_PASSWORD` | `""` | SMTP AUTH password. |
| `smtp_from` | `KNOTIA_SMTP_FROM` | `""` | From address; empty uses `no-reply@<domain>`. |

When SMTP is disabled or incomplete, email endpoints return
`503 mail_not_configured`. Sending failures return `502 mail_send_failed`.
Mail is sent with the standard library only (STARTTLS, implicit TLS and
SMTP AUTH PLAIN supported).

## 2. Account email endpoints

All endpoints require authentication and operate on the caller's account.

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/accounts/me/email` | `{email, verified, pending_email?, verified_at?, code_expires_at?}` |
| `PUT` | `/api/v1/accounts/me/email` | `{email}` normalizes the address, sends a 6-digit code and stores it as pending. |
| `POST` | `/api/v1/accounts/me/email/verify` | `{code}` confirms the pending address. |
| `DELETE` | `/api/v1/accounts/me/email` | Removes the private email record. |

- Addresses are trimmed, validated (single `@`, domain with `.`, no header
  characters, max 254 chars) and lower-cased.
- Codes are 6 digits, valid for 15 minutes, stored as SHA-256 hashes.
- Re-requesting a code within 30 seconds returns `429 rate_limited` with
  `Retry-After`; send and verify attempts are limited to 10 per hour per
  account.
- Wrong or expired codes return `400 invalid_verification_code`.
- Submitting an already verified address returns `400 invalid_input`.
- Changing the address keeps the old verified address until the new pending
  address is confirmed.
- Replacing the email record only happens after the SMTP send succeeds.
- Email addresses are never included in public account views, are persisted in
  the snapshot (`account_emails`), and are deleted when an account is
  anonymized or self-deleted.

## 3. Login alert emails

On successful password, two-factor or passkey login, if the account has a
verified email address and SMTP is configured, a plain-text notification email
is sent asynchronously containing:

- the account handle, UTC timestamp and login method;
- client IP and User-Agent (truncated to 300 chars);
- whether the device is new (`新しい端末からのログイン通知` subject);
- a link to the instance root for session review.

Delivery failures are logged and never block the login. Registration does not
send a login alert email.

## 4. Password reset by email (v0.8.88)

`POST /api/v1/auth/password-reset/email` (public) accepts `{ "email": "…" }`
and issues a one-time `kpr_…` reset code (30-minute expiry through the existing
`CreatePasswordReset` store method) when the address matches a verified
`account_emails` record whose account is not disabled. The code is emailed
together with the username, expiry and login-screen guidance. Any previous
reset code for the account is invalidated.

- Unknown, unverified or disabled-account addresses receive the same generic
  `200 { "status": "ok", "message": "…" }` response without sending mail, so
  the endpoint cannot enumerate accounts.
- The reset itself uses the existing `POST /api/v1/auth/password-reset`
  (`{username, code, new_password}`), which consumes the code and revokes all
  sessions, API tokens and remaining reset codes for the account.
- Rate limits: 5 requests per 5 minutes per client IP and 10 per hour per
  normalized email address (`429 rate_limited` + `Retry-After`).
- SMTP disabled/unconfigured returns `503 mail_not_configured`; delivery
  failures return `502 mail_send_failed`.
- Mail subjects are `KNOTIA パスワード再設定コード`; the body contains
  `ユーザー名`, `再設定コード`, the UTC expiry and the instance login URL when
  configured.

## 5. Per-event notification emails (v0.8.92)

Each account email record stores optional per-event email notification
preferences (`notify_types`). The 11 supported keys match Web Push
preference types: `follow`, `reply`, `mention`, `like`, `reaction`, `repost`,
`direct_message`, `poll_vote`, `scheduled_post`, `feedback_update` and
`login_alert`.

Defaults:

- Enabled: `follow`, `reply`, `mention`, `direct_message`, `login_alert`.
- Disabled: `like`, `reaction`, `repost`, `poll_vote`, `scheduled_post`,
  `feedback_update`.

Endpoints:

- `GET /api/v1/accounts/me/email` includes resolved `notify_types`.
- `GET /api/v1/accounts/me/email/preferences` returns `{ types, defaults }`.
- `PUT /api/v1/accounts/me/email/preferences` accepts `{ "types": { "<event>": bool } }`
  and merges the supplied keys into the stored overrides; unknown keys or an
  empty map return `400 invalid_input`.

Delivery behavior:

- The notification hook sends an asynchronous plain-text email when the
  account has a verified address, SMTP is configured and the event type is
  enabled. Notification emails contain the event summary text (actor + action)
  and a notifications link from `notificationSummaryText`; they never include
  post bodies, DM content or attachment details.
- Login alert emails remain the dedicated detailed message (timestamp, method,
  IP, User-Agent, new-device flag) and are controlled by the `login_alert`
  preference (default enabled). The generic notification hook skips
  `login_alert` to avoid duplicates.
- Notifications suppressed by a muted conversation are not emailed.
- Delivery failures are logged only and never block the originating action.
- Preferences persist in the snapshot within `account_emails` and are removed
  together with the email record.

## 6. Notification digests & test emails (v0.8.93)

Each account email record stores a delivery `frequency`:

- `instant` (default): each enabled notification event is emailed immediately
  (v0.8.92 behavior).
- `hourly` / `daily`: enabled non-login notification events are appended as
  summary entries (event type, summary text, timestamp; max 50 entries plus an
  overflow counter) to `digest_queue` with `digest_since` marking the first
  queued notification. When the window (1 hour or 24 hours from `digest_since`)
  has elapsed, the periodic maintenance loop (`ProcessDueEmailDigests`, every
  ~30 seconds) sends one combined plain-text email with subject
  `KNOTIA 通知まとめ（N件）`, the list of summaries, optional 「ほか N 件の
  通知があります。」 and the notifications link. The body never includes post
  or DM content.
- Switching back to `instant` flushes any queued digest on the next
  maintenance run. Login alert emails bypass the frequency setting and are
  always sent immediately.
- Conversation mutes suppress digest queueing like instant delivery. SMTP send
  failures keep the queue and defer the next attempt for 5 minutes. Queue and
  frequency persist in the snapshot inside `account_emails` and are deleted
  with the email record.

Endpoints:

- `GET /api/v1/accounts/me/email` includes resolved `frequency`.
- `GET /api/v1/accounts/me/email/preferences` returns
  `{ types, defaults, frequency, options }` where `options` lists the three
  supported frequency values with Japanese labels.
- `PUT /api/v1/accounts/me/email/preferences` accepts `{ "types": {...},
  "frequency": "instant|hourly|daily" }`; at least one of `types` or
  `frequency` is required and unknown values return `400 invalid_input`.
- `POST /api/v1/accounts/me/email/test` sends a synchronous `KNOTIA テストメール`
  to the verified address and returns `{ status: "sent", to, sent_at }`.
  Missing/unverified email returns `400 email_not_verified`; rate limit is 10
  per hour per account (`429 rate_limited` + `Retry-After`); SMTP disabled
  returns `503 mail_not_configured`; delivery failure returns
  `502 mail_send_failed`.

## 7. Quiet hours / do not disturb (v0.8.94)

Each account email record may store a local-time quiet window:

```json
"quiet_hours": {
  "enabled": true,
  "start": "22:00",
  "end": "07:00",
  "timezone_offset_minutes": 540
}
```

- Defaults: `enabled: false`, `start: "22:00"`, `end: "07:00"`,
  `timezone_offset_minutes: 0`.
- `start` and `end` must be `HH:MM` (00:00–23:59). When enabled they must
  differ; overnight windows (`start > end`) are supported. The timezone
  offset is in minutes east of UTC (−720 to 840).
- `GET /api/v1/accounts/me/email/preferences` returns resolved `quiet_hours`;
  `PUT` accepts `quiet_hours`, `types`, `frequency` or any combination of the
  three and re-evaluates `digest_not_before` (when the new window is active the
  not-before time becomes its end; otherwise pending entries become eligible).
  `GET /api/v1/accounts/me/email` also includes `quiet_hours`.
- While the quiet window is active, non-login notification emails are appended
  to `digest_queue` even with `frequency: "instant"`, and `digest_not_before`
  holds the UTC end of the current quiet window. Delivery waits until both the
  quiet window and any hourly/daily digest window have elapsed; the queued
  entries then go out as one `KNOTIA 通知まとめ（N件）` email.
- Login alert emails bypass quiet hours and are always sent immediately.
- Queue entries, quiet hours and the not-before time persist in the snapshot
  within `account_emails` and are removed with the email record.
