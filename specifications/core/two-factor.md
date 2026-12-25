# KNOTIA Core — Two-Factor Authentication (TOTP)

- Spec: `core/two-factor`
- Version: 0.4 (v0.8.80)

Accounts can enable time-based one-time password (TOTP, RFC 6238) as a second
factor for password logins, with one-time recovery codes for lost devices.
Instances can require enrollment for admin roles or all accounts, and
administrators can reset a user's TOTP state.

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
| `POST` | `/api/v1/auth/2fa/totp/setup` | Start enrollment; returns `{ secret, otpauth_url, qr_svg, expires_at }`. Fails `409 totp_already_enabled` when already enabled. Pending setup expires after 10 minutes. |
| `POST` | `/api/v1/auth/2fa/totp/confirm` | Body `{ code }`. Verifies the pending secret and enables TOTP; returns `{ enabled: true, recovery_codes: [8 codes], recovery_codes_remaining: 8 }` once. Errors: `400 totp_setup_expired`, `400 invalid_totp_code`. |
| `POST` | `/api/v1/auth/2fa/totp/disable` | Body `{ password, code }` (TOTP or recovery code). Errors: `401 invalid_credentials`, `400 invalid_totp_code`, `400 totp_not_enabled`. Clears secret, recovery codes, pending setup and replay state. |
| `POST` | `/api/v1/auth/2fa/totp/recovery-codes` | Body `{ password, code }` (TOTP or unused recovery code). Replaces all recovery codes with 8 new codes and returns `{ enabled: true, recovery_codes: [8 codes], recovery_codes_remaining: 8 }` once. Errors: `401 invalid_credentials`, `400 invalid_totp_code`, `400 totp_not_enabled`; rate limited. |

- `otpauth_url` uses issuer `KNOTIA` and label `KNOTIA:<username>` with
  `algorithm=SHA1`, `digits=6`, `period=30`.
- `qr_svg` is a self-contained SVG QR code (white background, 4-module quiet
  zone) encoded from `otpauth_url` by the server's byte-mode encoder (error
  correction level M, versions 1–10, automatic mask selection). The field is
  omitted if the URI does not fit (not reachable with valid usernames).
- Regenerating recovery codes invalidates every previous code immediately; a
  TOTP code confirms without consuming its time step, while confirming with a
  recovery code consumes that code. The new codes are shown once.
- Account anonymization also clears TOTP state.

## 3. Instance enrollment policy (v0.8.76)

- Setting `two_factor_policy` (`KNOTIA_TWO_FACTOR_POLICY`, runtime select):
  - `off` (default): TOTP is optional.
  - `admins`: accounts with admin roles (`admin`, `moderator`, `operator`)
    must enroll.
  - `all`: every account must enroll.
- Setting `two_factor_accept_passkey` (`KNOTIA_TWO_FACTOR_ACCEPT_PASSKEY`,
  runtime bool, default `false`): when enabled, an account with at least one
  registered passkey satisfies the enrollment policy and is exempt even when
  logging in with a password. The exemption is evaluated dynamically, so
  existing sessions/tokens are released immediately and removing the last
  passkey puts the account back in scope.
- An in-scope account without confirmed TOTP can still authenticate and receive
  a session or API token, but every authenticated request except the
  enrollment allowlist fails with `403 two_factor_enrollment_required`:
  - `GET /api/v1/auth/me`
  - `GET /api/v1/auth/2fa`
  - `POST /api/v1/auth/2fa/totp/setup`
  - `POST /api/v1/auth/2fa/totp/confirm`
  - `POST /api/v1/auth/logout`
- The restriction is evaluated dynamically, so existing sessions and API
  tokens of accounts that become in scope are restricted immediately, and are
  released as soon as TOTP enrollment is confirmed.
- Auth responses (`register`, `login`, `login/2fa`, passkey login, `me`)
  include `account.two_factor_enrollment_required: true` while enrollment is
  pending.
- Public/optional-auth read endpoints remain public, but a restricted session
  or token is treated as anonymous there rather than granting account access.
- Passkey login still completes without a TOTP code, but if the account is in
  scope and has no confirmed TOTP, the enrollment gate applies after login
  unless `two_factor_accept_passkey` is enabled and the account has a
  registered passkey (in which case it is exempt).

## 4. Administrator TOTP reset (v0.8.76)

- Admin user summaries and details include `two_factor_enabled` and
  `recovery_codes_remaining`.
- `POST /api/v1/admin/users/{id}/2fa/reset` (requires `users.reset` scope;
  scoped admins cannot modify full-admin accounts):
  - Clears the target's TOTP secret, recovery code hashes, pending setup and
    replay state.
  - Returns `{ account_id, was_enabled, totp_enabled: false, recovery_codes_remaining: 0 }`.
  - Records audit action `user.reset_2fa` with `was_enabled=<bool>`.
  - Refuses resetting one's own account (`400 invalid_input`); use Settings →
  認証・API to disable your own TOTP with password + code.
  - Existing target sessions and API tokens are not revoked.
- If the target must enroll under the current policy, their next authenticated
  request enters the enrollment gate until they register TOTP again.

## 5. Login flow

1. `POST /api/v1/auth/login` with `{ username, password }`.
   - When TOTP is disabled, returns `{ account, token }` and a session cookie
     (the account may carry `two_factor_enrollment_required: true`).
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

## 6. Web UI

- Login screen: after a password login that requires 2FA, shows a code input
  (`123456 または ABCDE-FGHIJ`) and 認証してログイン / ログインに戻る buttons.
- Enrollment gate (policy): when the signed-in account must enroll, the app
  shows a blocking gate instead of the main shell with a heading
  「2段階認証の登録が必要です」, QR code, secret/URI copy buttons, 6-digit
  confirmation, QR reissue and logout. After confirmation, recovery codes are
  shown once with copy-all and an 「アプリを開く」 button.
- Settings → セキュリティ → 2段階認証（TOTP）:
  - Disabled: status badge and 「2段階認証をセットアップ」.
  - Setup: QR code, secret and otpauth URI with copy buttons, 6-digit code
    input, 「確認して有効にする」/キャンセル.
  - Enabled: 有効 badge, remaining recovery codes, disable form
    (password + TOTP/recovery code), and 「リカバリーコードを再発行…」 form
    (password + TOTP/recovery code; new codes shown once at the top).
  - Recovery codes are displayed once after confirmation with copy-all; they
    can be dismissed and are not shown again.
- Admin → ユーザー詳細: TOTP 状態 (有効/無効, remaining recovery codes) and
  「2段階認証をリセット」 for other accounts when permitted; the user list shows
  a 2FA badge for accounts with TOTP enabled.

## 7. Deferred

- Login notification emails/webhooks and automatic blocking policies for
  repeated failed logins are candidates for later security releases.
