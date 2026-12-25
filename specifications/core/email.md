# KNOTIA Core — Email Addresses, Login Alerts & SMTP

- Spec: `core/email`
- Version: 0.1 (v0.8.87)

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
