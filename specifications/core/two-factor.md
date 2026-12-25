# KNOTIA Core — Two-Factor Authentication (TOTP)

- Spec: `core/two-factor`
- Version: 0.1 (v0.8.74)

Accounts can enable time-based one-time password (TOTP, RFC 6238) as a second
factor for password logins, with one-time recovery codes for lost devices.

## 1. Algorithm and parameters

- HMAC-SHA1, 6 digits, 30-second step (standard authenticator app defaults).
- Secrets are 20 random bytes (160 bits), Base32-encoded without padding.
- Verification accepts the current step and ±1 step (30s) of clock skew.
- A successful login consumes the matched time step, so the same code cannot
  be replayed later within the skew window.
- Recovery codes: 8 codes generated on enrollment, each 10 hex characters
  formatted `XXXXX-XXXXX`. Only SHA-256 hashes are stored; matching ignores
  case, spaces and hyphens. Each code is single-use.
- Setups, secrets and recovery hashes live in the state snapshot
  (`totp_secrets`, `totp_recovery_codes`). Pending setups, login challenges and
  replay state are in memory only.

## 2. Enrollment and management API

Authenticated account (session or API token) required.

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/api/v1/auth/2fa` | `{ totp_enabled, recovery_codes_remaining, setup_pending }` |
| `POST` | `/api/v1/auth/2fa/totp/setup` | Start enrollment; returns `{ secret, otpauth_url, expires_at }`. Fails `409 totp_already_enabled` when already enabled. Pending setup expires after 10 minutes. |
| `POST` | `/api/v1/auth/2fa/totp/confirm` | Body `{ code }`. Verifies the pending secret and enables TOTP; returns `{ enabled: true, recovery_codes: [8 codes], recovery_codes_remaining: 8 }` once. Errors: `400 totp_setup_expired`, `400 invalid_totp_code`. |
| `POST` | `/api/v1/auth/2fa/totp/disable` | Body `{ password, code }` (TOTP or recovery code). Errors: `401 invalid_credentials`, `400 invalid_totp_code`, `400 totp_not_enabled`. Clears secret, recovery codes, pending setup and replay state. |

- `otpauth_url` uses issuer `KNOTIA` and label `KNOTIA:<username>` with
  `algorithm=SHA1`, `digits=6`, `period=30`.
- QR code image generation is not provided; clients display the secret and
  URI for manual entry or import.
- Account anonymization also clears TOTP state.

## 3. Login flow

1. `POST /api/v1/auth/login` with `{ username, password }`.
   - When TOTP is disabled, behavior is unchanged: `{ account, token }` and a
     session cookie.
   - When TOTP is enabled, no session is created or cookie set. The response
     is `{ totp_required: true, challenge_token, expires_at }`.
2. `POST /api/v1/auth/login/2fa` with `{ challenge_token, code }`.
   - `code` may be a current TOTP code or an unused recovery code.
   - On success: `{ account, token, used_recovery_code, recovery_codes_remaining }`
     with session cookie; the challenge is deleted.
   - On failure: `401 invalid_totp_code`; a challenge allows 5 failed attempts
     before being invalidated (`401 invalid_challenge` thereafter). Expired
     challenges last 5 minutes.
   - Login second-factor attempts are rate limited per IP (10 per 5 minutes,
     `429 rate_limited` with `Retry-After`).
3. Passkey (WebAuthn) login completes without a TOTP step; a passkey already
   provides possession + user verification.

## 4. Web UI

- Login screen: after a password login that requires 2FA, shows a code input
  (`123456 または ABCDE-FGHIJ`) and 認証してログイン / ログインに戻る buttons.
- Settings → セキュリティ → 2段階認証（TOTP）:
  - Disabled: status badge and 「2段階認証をセットアップ」.
  - Setup: secret and otpauth URI with copy buttons, 6-digit code input,
    「確認して有効にする」/キャンセル.
  - Enabled: 有効 badge, remaining recovery codes, and disable form
    (password + TOTP/recovery code).
  - Recovery codes are displayed once after confirmation with copy-all; they
    can be dismissed and are not shown again.

## 5. Deferred

- QR code rendering, admin-initiated TOTP reset, and account-level policy
  enforcement are candidates for later security releases.
